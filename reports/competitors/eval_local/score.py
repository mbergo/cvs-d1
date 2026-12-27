"""Accuracy per question type from a runner's rows ({type, target, pred} per row; a row with no pred counts as wrong)."""
import json, sys
from collections import defaultdict


def ok(r):
    if "pred" not in r:
        return False
    return sorted(r["pred"]) == sorted(r["target"]) if r["type"] == "multilabel" else r["pred"] == r["target"]


def score(rows):
    n, hit = defaultdict(int), defaultdict(int)
    for r in rows:
        for k in (r["type"], "all"):
            n[k] += 1
            hit[k] += ok(r)
    return {k: (round(100 * hit[k] / n[k], 1), n[k]) for k in ("all", "binary", "multiclass", "multilabel") if n[k]}


if __name__ == "__main__":
    for path in sys.argv[1:]:
        d = json.load(open(path))
        print(path, score(d["rows"]), "errors:", sum("error" in r for r in d["rows"]))
