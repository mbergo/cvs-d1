"""A/B versions of engine/tree.py on one loaded model: replay a test file's Jev-shaped requests through
TreeServer.score_requests, in process. Per version: wall time per mode (requests per call), agreement with the first
version (score differences, decisions changed), a synchronized time split per section (--profile) and a tiny request.
How the 2026-10-05 engine was measured (reports/engine_2026-10-05/README.md).

usage (GPU box, from the repo root; old versions come from `git show <rev>:src/cvs_d1/engine/tree.py > /tmp/tree_old.py`):
  uv run python scripts/eval/engine_bench.py --variants old=/tmp/tree_old.py,new=src/cvs_d1/engine/tree.py \
      --modes 1,4,16 --every 2 --profile new --out bench.json
dry run of the script itself (CPU, tiny random model, real tokenizer):  ... --dry --limit 12
"""

import argparse
import importlib.util
import json
import sys
import time
from collections import defaultdict
from pathlib import Path

import torch

REPO = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(REPO / "scripts/eval/competitors"))

from workload import requests as jev_groups  # noqa: E402

from cvs_d1.core.options import with_option_lists  # noqa: E402
from cvs_d1.core.schemas import parse_request  # noqa: E402
from cvs_d1.data.providers import jev_request  # noqa: E402
from cvs_d1.engine.qwen35 import BASE, Qwen35Scorer  # noqa: E402
from cvs_d1.server.compat import to_native  # noqa: E402
from cvs_d1.types import DecisionRequest  # noqa: E402


def load_variant(name, path):
    spec = importlib.util.spec_from_file_location(f"cvs_d1.engine.tree_{name}", path)
    mod = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = mod
    spec.loader.exec_module(mod)
    return mod


def sync():
    if torch.cuda.is_available():
        torch.cuda.synchronize()


def dry_server(tree_mod):
    """A TreeServer around a tiny random Qwen3.5 (CPU) with the real tokenizer: exercises every code path but fla."""
    from transformers import AutoTokenizer, Qwen3_5ForCausalLM, Qwen3_5TextConfig

    tok = AutoTokenizer.from_pretrained(BASE[0], revision=BASE[1])
    cfg = Qwen3_5TextConfig(vocab_size=len(tok), hidden_size=32, intermediate_size=64, num_hidden_layers=4, num_attention_heads=4,
                            num_key_value_heads=2, head_dim=8, linear_conv_kernel_dim=4, linear_key_head_dim=8, linear_value_head_dim=8,
                            linear_num_key_heads=2, linear_num_value_heads=4, initializer_range=0.2)  # fmt: skip
    torch.manual_seed(0)
    sc = object.__new__(Qwen35Scorer)
    sc.tokenizer, sc.max_length, sc.device, sc.dtype = tok, 32768, "cpu", "float32"
    sc.pad = tok.pad_token_id if tok.pad_token_id is not None else tok.eos_token_id
    sc.model = Qwen3_5ForCausalLM(cfg).float().eval()
    sc.answer_ids = [sc.tokens(s)[0] for s in ("yes", "no")]
    ts = object.__new__(tree_mod.TreeServer)
    ts.sc, ts.max_batch_tokens, ts.device = sc, 16384, "cpu"
    return ts


def decisions(per, reqs):
    """One hashable decision per question: argmax for a choice, the yes/no pattern otherwise."""
    out = []
    for r, scores in zip(reqs, per, strict=True):
        for q, s in zip(r.questions, scores, strict=True):
            out.append(max(range(len(s)), key=s.__getitem__) if q.type == "multiclass" else tuple(x > 0 for x in s))
    return out


class Prof:
    def __init__(self):
        self.t, self.n, self.undo = defaultdict(float), defaultdict(int), []

    def wrap(self, obj, attr, name):
        fn = getattr(obj, attr)

        def timed(*a, **k):
            sync()
            t0 = time.perf_counter()
            out = fn(*a, **k)
            sync()
            self.t[name] += time.perf_counter() - t0
            self.n[name] += 1
            return out

        setattr(obj, attr, timed)
        self.undo.append((obj, attr, fn))

    def restore(self):
        for obj, attr, fn in reversed(self.undo):
            setattr(obj, attr, fn)


def profile(mod, ts, groups):
    p, dec = Prof(), ts.sc.decoder()
    for attr in ("pack", "score", "deltanet", "bucketed_rule", "chunk_rule", "attention"):
        if hasattr(mod, attr):
            p.wrap(mod, attr, attr)
    p.wrap(dec.embed_tokens, "forward", "embed")
    for layer in dec.layers:
        p.wrap(layer.mlp, "forward", "mlp")
        p.wrap(layer.input_layernorm, "forward", "norms")
        p.wrap(layer.post_attention_layernorm, "forward", "norms")
        if layer.block_type == "full_attention" and not hasattr(mod, "attention"):
            p.wrap(layer.self_attn, "forward", "attention")
    sync()
    t0, tok = time.perf_counter(), 0.0
    for g in groups:
        tok += mod.TreeServer.score_requests(ts, g)[1]["tokenize_ms"] / 1e3
    total = time.perf_counter() - t0
    p.restore()
    t = dict(p.t)
    t |= {"total": total, "tokenize_and_trees": tok, "deltanet_around_kernel": t.get("deltanet", 0) - t.get("chunk_rule", 0)}
    t["forward_rest"] = t.get("score", 0) - sum(t.get(k, 0) for k in ("pack", "deltanet", "attention", "mlp", "norms", "embed"))
    return {k: round(v, 3) for k, v in t.items()} | {"calls": dict(p.n)}


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--variants", required=True, help="name=path/to/tree.py,... (the first is the reference)")
    ap.add_argument("--adapter", default="weights/cvs_d1_4b_vision")
    ap.add_argument("--data", default="data/eval2.jsonl")
    ap.add_argument("--modes", default="1,4")
    ap.add_argument("--profile", default="", help="variant names to profile (modes 1 and 4)")
    ap.add_argument("--limit", type=int)
    ap.add_argument("--every", type=int, default=1)
    ap.add_argument("--max-batch-tokens", type=int)
    ap.add_argument("--dry", action="store_true")
    ap.add_argument("--out", required=True)
    a = ap.parse_args()
    mods = {n: load_variant(n, p) for n, p in (v.split("=") for v in a.variants.split(","))}
    first = next(iter(mods.values()))
    if a.dry:
        ts = dry_server(first)
    else:
        ts = first.TreeServer(a.adapter, merge=True)
        ts.warm_kernels()
    if a.max_batch_tokens:
        ts.max_batch_tokens = a.max_batch_tokens
    reqs = []
    for state, exs in jev_groups(REPO / a.data):
        body, _ = jev_request("m", state, exs)
        reqs.append(parse_request(with_option_lists(to_native(DecisionRequest.model_validate(body)))))
    reqs = reqs[:: a.every][: a.limit]
    tiny = parse_request(
        {"state": "The invoice was paid on 3 March.", "questions": [{"id": "a", "type": "binary", "instruction": "Was it paid?"}]}
    )
    res, ref = {"requests": len(reqs), "variants": {}}, None
    for name, mod in mods.items():
        run = lambda group, mod=mod: mod.TreeServer.score_requests(ts, group)
        with torch.inference_mode():
            for i in range(0, min(len(reqs), 48), 4):  # warm-up: shapes, kernels
                run(reqs[i : i + 4])
            out = {"modes": {}}
            for g in (int(x) for x in a.modes.split(",")):
                sync()
                t0, per, agg = time.perf_counter(), [], defaultdict(float)
                for i in range(0, len(reqs), g):
                    p, stats = run(reqs[i : i + g])
                    per += p
                    for k in ("tokenize_ms", "model_ms", "batches", "input_tokens", "padded_tokens"):
                        agg[k] += stats[k]
                wall = time.perf_counter() - t0
                d = decisions(per, reqs)
                if ref is None:
                    ref = (per, d)
                flat = lambda pp: torch.tensor([x for r in pp for q in r for x in q])
                diff = (flat(per) - flat(ref[0])).abs()
                out["modes"][g] = {
                    "wall_s": round(wall, 2),
                    **{k: round(v, 1) for k, v in agg.items()},
                    "max_abs_score_diff": round(float(diff.max()), 4),
                    "mean_abs_score_diff": round(float(diff.mean()), 5),
                    "decisions_changed": sum(x != y for x, y in zip(d, ref[1], strict=True)),
                    "decisions": len(d),
                }
                print(name, g, out["modes"][g], flush=True)
            for _ in range(5):
                run([tiny])
            sync()
            t0 = time.perf_counter()
            for _ in range(30):
                run([tiny])
            out["tiny_request_ms"] = round((time.perf_counter() - t0) / 30 * 1e3, 2)
            print(name, "tiny request", out["tiny_request_ms"], "ms", flush=True)
            if name in a.profile.split(","):
                for g in (1, 4):
                    out[f"profile_{g}"] = profile(mod, ts, [reqs[i : i + g] for i in range(0, len(reqs), g)])
                    print(name, f"profile {g}", out[f"profile_{g}"], flush=True)
        res["variants"][name] = out
        Path(a.out).write_text(json.dumps(res, indent=1))


if __name__ == "__main__":
    main()
