"""The Gemma 4 engine on a tiny random Gemma 4 (CPU, fp32): score_trees equals each leaf's standalone sequence, in any
batch split; cvs_d1.engine.tree.score hands Gemma scorers to it; base_of / is_gemma pick the engine from an adapter."""

import json
import random

import torch
from transformers import Gemma4ForCausalLM, Gemma4TextConfig

from cvs_d1.engine import tree
from cvs_d1.engine.gemma4 import Gemma4Scorer, base_of, is_gemma
from cvs_d1.engine.tree import build_tree, leaf_paths


def tiny_lm(vocab=64):
    torch.manual_seed(0)
    cfg = Gemma4TextConfig(
        vocab_size=vocab,
        vocab_size_per_layer_input=vocab,
        hidden_size=32,
        hidden_size_per_layer_input=8,
        intermediate_size=64,
        num_hidden_layers=4,
        num_attention_heads=4,
        num_key_value_heads=2,
        head_dim=8,
        sliding_window=4,  # shorter than the sequences: the sliding-attention layers really cut context
        layer_types=["sliding_attention", "full_attention", "sliding_attention", "full_attention"],
        initializer_range=0.2,
    )
    return Gemma4ForCausalLM(cfg).float()


def tiny_scorer(lm, max_batch_tokens=16384):
    sc = object.__new__(Gemma4Scorer)  # no download: the model and the readout tokens are set by hand
    sc.model, sc.device, sc.pad, sc.answer_ids, sc.max_batch_tokens = lm, "cpu", 0, [1, 2], max_batch_tokens
    return sc


def test_score_trees_matches_full_sequences():
    lm, rnd = tiny_lm(), random.Random(0)
    tok = lambda n: [rnd.randrange(3, 64) for _ in range(n)]
    trees = [build_tree(tok(5), [(tok(3), [tok(2), tok(4), tok(1)]), (tok(1), [tok(3), tok(3)])]), build_tree(tok(2), [(tok(6), [tok(1)])])]
    trees.append(build_tree(tok(12), [(tok(1), [tok(1)])]))
    sc = tiny_scorer(lm)
    w = torch.randn(7)

    scores = tree.score(sc, trees)  # dispatches to Gemma4Scorer.score_trees
    (scores * w).sum().backward()
    grads = {n: p.grad.clone() for n, p in lm.named_parameters() if p.grad is not None}
    lm.zero_grad()

    paths = [[t["ids"][i] for i in p] for t in trees for p in leaf_paths(t)]
    full = torch.stack([sc.readout(lm.model(input_ids=torch.tensor([p]), use_cache=False).last_hidden_state[0, -1]) for p in paths])
    (full * w).sum().backward()

    assert torch.allclose(scores, full, atol=1e-4), (scores, full)  # right padding changes nothing
    assert grads, "no gradient reached the model"
    for n, p in lm.named_parameters():
        if p.grad is not None:
            assert (grads[n] - p.grad).abs().max() <= 5e-4 * p.grad.abs().max() + 1e-7, n
    small = tree.score(tiny_scorer(lm, max_batch_tokens=8), trees)  # one sequence per batch
    assert torch.allclose(small, full, atol=1e-4)


def test_engine_is_picked_from_the_adapter(tmp_path):
    (tmp_path / "adapter_config.json").write_text(json.dumps({"base_model_name_or_path": "google/gemma-4-26B-A4B"}))
    assert base_of(tmp_path) == "google/gemma-4-26B-A4B" and is_gemma(base_of(tmp_path))
    assert base_of(tmp_path / "missing") is None and base_of(None) is None
    assert not is_gemma("Qwen/Qwen3.5-4B") and not is_gemma(None)


def test_finetune_end_to_end_on_a_tiny_gemma(tmp_path, monkeypatch):
    """`cvs-d1 finetune --base gemma-4-e4b`, then continuing from that adapter (the base is read from it): encode, LoRA
    on the attention projections, batches, loss, validation, checkpoints."""
    from cvs_d1.training import finetune

    class Tiny(Gemma4Scorer):
        meta = {"model": "google/gemma-4-tiny", "revision": None, "prompt": "tiny"}  # noqa: RUF012 read-only here

        def __init__(self, base=None, max_batch_tokens=16384, **_):
            self.model, self.device, self.pad, self.answer_ids, self.max_length = tiny_lm(300), "cpu", 0, [1, 2], 4096
            self.max_batch_tokens = max_batch_tokens

        def entry(self, state, q):
            tok = lambda t: [3 + ord(c) % 290 for c in t]
            answers = ["Yes"] if q.type == "binary" else [c.description for c in q.candidates]
            e = {"root": [1, *tok(state)], "branches": [[*tok(q.instruction[:24]), 2, *tok(a)[:6]] for a in answers], "n": len(answers)}
            e["length"] = len(e["root"]) + max(map(len, e["branches"]))
            return e

    monkeypatch.setattr(finetune, "Gemma4Scorer", Tiny)
    rnd, rows = random.Random(0), []
    for i in range(40):
        state = f"ticket {i}: " + " ".join(rnd.choice(["refund", "late", "broken", "thanks"]) for _ in range(6))
        c = [{"id": x, "description": f"team {x}"} for x in "abc"]
        rows.append(
            [
                {"state": state, "question": {"type": "binary", "instruction": "Is it urgent?"}, "target": i % 2 == 0},
                {"state": state, "question": {"type": "multiclass", "instruction": "Which team?", "candidates": c}, "target": "abc"[i % 3]},
            ][i % 2]
        )
    data = tmp_path / "train.jsonl"
    data.write_text("".join(json.dumps(r) + "\n" for r in rows))
    ft = finetune.train("finetune", str(data), tmp_path / "ft", batch_tokens=512, grad_accum=2, eval_every=5, lora_r=4, base="gemma-4-e4b")
    assert ft["base"] == "google/gemma-4-tiny" and (tmp_path / "ft/adapter/adapter_model.safetensors").exists()
    cfg = json.loads((tmp_path / "ft/adapter/adapter_config.json").read_text())
    assert sorted(cfg["target_modules"]) == ["k_proj", "o_proj", "q_proj", "v_proj"]  # the tool-decision LoRA's own targets
    cfg["base_model_name_or_path"] = "google/gemma-4-tiny"  # as a real run records it
    (tmp_path / "ft/adapter/adapter_config.json").write_text(json.dumps(cfg))
    again = finetune.train("finetune", str(data), tmp_path / "ft2", init=str(tmp_path / "ft/adapter"), epochs=1, batch_tokens=512)
    assert again["base"] == "google/gemma-4-tiny" and again["best"]["n"] == 2  # no --base: read from the adapter
