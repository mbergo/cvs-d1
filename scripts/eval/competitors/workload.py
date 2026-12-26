"""Where `cvs-d1 serve` spends its time on a test file sent through Jev's request shape (the competitors' protocol).

Tokenizer only: no weights, no GPU. 1. Token counts of TreeServer's tree per request (text once, each question once, one
leaf per option), and with --llm2jev PATH (a checkout of tic-top/llm2jev, MIT) of jpt-4b's prompt (shared prefix + one
suffix per question, one readout token). 2. A least-squares fit of our own latency sweep (reports/bench/
cvs_d1_4b_qsweep_l40s: one request at a time, in process, L40S) on fixed / per token / attention-over-the-text terms,
applied to these requests: how much of the wall time is fixed overhead, linear compute and dense-mask attention.

usage: uv run python scripts/eval/competitors/workload.py [--data data/eval2.jsonl] [--llm2jev ~/src/llm2jev]
"""

import argparse
import json
import statistics
import sys
from pathlib import Path

import numpy as np
from transformers import AutoTokenizer

from cvs_d1.core.options import with_option_lists
from cvs_d1.core.schemas import parse_request
from cvs_d1.data import load
from cvs_d1.data.providers import jev_request
from cvs_d1.engine.qwen35 import BASE, Qwen35Scorer
from cvs_d1.engine.tree import split_branches
from cvs_d1.server.compat import to_native
from cvs_d1.types import DecisionRequest

ROOT = Path(__file__).resolve().parents[3]
MAX_QUESTIONS = 64  # score_systemone.py's request chunking


def requests(path):
    """(state, examples) per request, as score_systemone.py sends them."""
    groups = {}
    for ex in load(path, {"test"}):
        groups.setdefault(ex["source_id"], (ex["state"], []))[1].append(ex)
    for state, exs in groups.values():
        cur, n = [], 0
        for ex in exs:
            k = len(ex["question"]["candidates"]) if ex["question"]["type"] == "multilabel" else 1
            if cur and n + k > MAX_QUESTIONS:
                yield state, cur
                cur, n = [], 0
            cur.append(ex)
            n += k
        yield state, cur


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--data", default="data/eval2.jsonl")
    ap.add_argument("--bench", default="reports/bench/cvs_d1_4b_qsweep_l40s/bench.json")
    ap.add_argument("--llm2jev", help="a checkout of llm2jev: also count jpt-4b's prompt tokens")
    a = ap.parse_args()
    tok = AutoTokenizer.from_pretrained(BASE[0], revision=BASE[1])
    sc = object.__new__(Qwen35Scorer)  # the prompt code only: no model is loaded
    sc.tokenizer, sc.max_length = tok, 10**9
    jp = labels = None
    if a.llm2jev:
        sys.path.insert(0, str(Path(a.llm2jev).expanduser()))
        from llm2jev import prompt as jp

        chat = [{"role": "user", "content": "x"}]
        tail = tok.apply_chat_template(chat, tokenize=False, add_generation_prompt=True, enable_thinking=False)
        labels, _ = jp.find_labels(tok, tail + jp.ANSWER)

    rows = []
    for state, exs in requests(ROOT / a.data):
        body, _ = jev_request("m", state, exs)
        r = parse_request(with_option_lists(to_native(DecisionRequest.model_validate(body))))
        parts = [split_branches(sc.entry(r.state, q)["branches"]) for q in r.questions]
        row = {
            "questions": len(parts),
            "root": len(sc.root(r.state)[0]),
            "qseg": sum(len(q) for q, _ in parts),
            "leaves": sum(len(ls) for _, ls in parts),
            "leaf_tokens": sum(len(leaf) for _, ls in parts for leaf in ls),
        }
        row["T"] = row["root"] + row["qseg"] + row["leaf_tokens"]
        if jp:
            prefix, prompts, _ = jp.render(tok, body["state"], body["questions"], labels)
            n = len(tok.encode(prefix, add_special_tokens=False))
            row |= {"jpt_prefix": n, "jpt_suffix": sum(len(tok.encode(t, add_special_tokens=False)) - n for t, _ in prompts.values())}
        rows.append(row)

    def tot(k):
        return sum(r[k] for r in rows)

    n = len(rows)
    print(f"{a.data}: {n} requests, {tot('questions')} Jev questions ({tot('questions') / n:.1f} per request)")
    print(f"text tokens: {tot('root'):,} (median {statistics.median(r['root'] for r in rows):.0f}, max {max(r['root'] for r in rows):,})")
    print(
        f"our tree: text {tot('root'):,} + questions {tot('qseg'):,} + {tot('leaves')} leaves {tot('leaf_tokens'):,} "
        f"({tot('leaf_tokens') / tot('leaves'):.1f} tokens each, {100 * tot('leaf_tokens') / tot('T'):.1f}% of the total) = {tot('T'):,}"
    )
    if jp:
        both = tot("jpt_prefix") + tot("jpt_suffix")
        print(f"jpt-4b: prefix {tot('jpt_prefix'):,} + suffixes {tot('jpt_suffix'):,} = {both:,}; one readout per question")

    cells = [c for c in json.loads((ROOT / a.bench).read_text())["rows"] if c.get("model_ms_p50")]
    T, S, Q = (np.array([c[k] for c in cells], float) for k in ("input_tokens", "state_tokens", "questions"))
    y = np.array([c["model_ms_p50"] for c in cells])
    X = np.stack([np.ones_like(T), T, S**2, (T - S) * S, Q], 1)
    coef, *_ = np.linalg.lstsq(X / y[:, None], np.ones_like(y), rcond=None)  # relative error
    err = np.abs(X @ coef - y) / y
    print(f"fit of {a.bench} ({len(cells)} cells): median error {100 * np.median(err):.0f}%, max {100 * err.max():.0f}%")
    t, s, q = (np.array([r[k] for r in rows], float) for k in ("T", "root", "questions"))
    parts = {
        f"fixed per request ({coef[0]:.0f} ms)": coef[0] * n,
        f"per token ({1e3 * coef[1]:.0f} us)": coef[1] * t.sum(),
        "attention over the text (text tokens squared)": coef[2] * (s**2).sum(),
        "branches attending to the text (branch x text tokens)": coef[3] * ((t - s) * s).sum(),
        f"per question ({coef[4]:.1f} ms)": coef[4] * q.sum(),
    }
    total = sum(parts.values())
    for k, v in parts.items():
        print(f"  {k}: {v / 1e3:.0f} s ({100 * v / total:.0f}%)")
    print(f"  modeled, one request at a time: {total / 1e3:.0f} s")


if __name__ == "__main__":
    main()
