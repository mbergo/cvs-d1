"""Tables of the question sweep (`cvs-d1 bench`, 1 to 50 questions on one text, A10G / L40S / H100) for one engine
version next to the version before it: latency, speed-up, throughput, memory, cost of an extra question.

Reads reports/bench/<new>_{a10g,l40s,h100}/bench.json and reports/bench/<old>_{...}/bench.json; prints markdown
(the body of reports/bench/cvs_d1_4b_qsweep_v042_summary.md; docs/speed.md and website/content/hardware.md quote it).

usage: uv run python scripts/eval/qsweep_summary.py [--new cvs_d1_4b_qsweep_v042] [--old cvs_d1_4b_qsweep] [--names 0.4.2,0.4.1]
"""

import argparse
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2] / "reports/bench"
GPUS = {"a10g": "A10G 24 GB", "l40s": "L40S 48 GB", "h100": "H100 80 GB"}
TOKENS, QUESTIONS = [512, 2048, 8192, 16384, 32000], [1, 5, 10, 25, 50]


def load(prefix):
    """{gpu: {(text tokens, questions): row}} for the sweep's own cells (3 options per question)."""
    out = {}
    for g in GPUS:
        p = ROOT / f"{prefix}_{g}/bench.json"
        if p.exists():
            rows = json.loads(p.read_text())["rows"]
            out[g] = {(r["state_tokens"], r["questions"]): r for r in rows if r["candidates"] == 3 and r["type"] == "multiclass"}
    return out


def ms(r):
    return r.get("e2e_ms_p50") if r else None


def fmt(v):
    return "—" if v is None else f"{v:,.0f}"


def table(head, rows):
    return "\n".join(["| " + " | ".join(head) + " |", "|---" * len(head) + "|", *("| " + " | ".join(r) + " |" for r in rows)])


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--new", default="cvs_d1_4b_qsweep_v042")
    ap.add_argument("--old", default="cvs_d1_4b_qsweep")
    ap.add_argument("--names", default="0.4.2,0.4.1")
    a = ap.parse_args()
    new, old = load(a.new), load(a.old)
    n_new, n_old = a.names.split(",")
    gpus = [g for g in GPUS if g in new]

    print(f"### One request, one question: {n_old} and {n_new}, p50 ms\n")
    head = ["text tokens"] + [f"{GPUS[g].split()[0]} {v}" for g in gpus for v in (n_old, n_new, "faster")]
    rows = []
    for t in TOKENS:
        row = [f"{t:,}"]
        for g in gpus:
            o, n = ms(old.get(g, {}).get((t, 1))), ms(new[g].get((t, 1)))
            row += [fmt(o), f"**{fmt(n)}**", f"{o / n:.1f}×" if o and n else "—"]
        rows.append(row)
    print(table(head, rows))

    print(f"\n### Latency, p50 ms, {n_new} (one request, one text, 3 options per question)\n")
    rows = []
    for g in gpus:
        for t in TOKENS:
            c = [ms(new[g].get((t, q))) for q in QUESTIONS]
            rows.append([GPUS[g], f"{t:,}", *map(fmt, c), f"{c[-1] / c[0]:.1f}×" if c[0] and c[-1] else "—"])
    print(table(["GPU", "text tokens", *(f"{q} q" for q in QUESTIONS), "50 q ÷ 1 q"], rows))

    print(f"\n### How many times faster than {n_old} (same cell)\n")
    rows = []
    for g in gpus:
        for t in TOKENS:
            c = [(ms(old.get(g, {}).get((t, q))), ms(new[g].get((t, q)))) for q in QUESTIONS]
            rows.append([GPUS[g], f"{t:,}", *(f"{o / n:.1f}×" if o and n else "—" for o, n in c)])
    print(table(["GPU", "text tokens", *(f"{q} q" for q in QUESTIONS)], rows))

    print("\n### Decisions per second inside one request (questions ÷ latency)\n")
    rows = []
    for g in gpus:
        for t in TOKENS:
            dps = [1e3 * q / v if (v := ms(new[g].get((t, q)))) else None for q in QUESTIONS]
            rows.append([GPUS[g], f"{t:,}", *("—" if d is None else f"{d:.2g}" if d < 10 else f"{d:.1f}" for d in dps)])
    print(table(["GPU", "text tokens", *(f"{q} q" for q in QUESTIONS)], rows))

    print(f"\n### Peak GPU memory, GiB: allocated by tensors / reserved by PyTorch, largest of the GPUs ({n_old} in brackets)\n")

    def mem(src, t, q):
        cells = [src[g].get((t, q)) for g in src if src[g].get((t, q)) and src[g][(t, q)].get("cuda_peak_allocated_mb")]
        if not cells:
            return None
        return max(c["cuda_peak_allocated_mb"] for c in cells) / 1024, max(c["cuda_peak_reserved_mb"] for c in cells) / 1024

    rows = []
    for t in TOKENS:
        row = [f"{t:,}"]
        for q in QUESTIONS:
            n, o = mem(new, t, q), mem(old, t, q)
            row.append("—" if not n else f"{n[0]:.1f} / {n[1]:.1f}" + (f" ({o[0]:.1f} / {o[1]:.1f})" if o else ""))
        rows.append(row)
    print(table(["text tokens", *(f"{q} q" for q in QUESTIONS)], rows))

    print("\n### Extra time per added question, ms ((50 q − 1 q) ÷ 49)\n")
    rows = []
    for t in TOKENS:
        c = [(ms(new[g].get((t, 1))), ms(new[g].get((t, 50)))) for g in gpus]
        rows.append([f"{t:,}", *(f"{(b - x) / 49:.1f}" if x and b else "—" for x, b in c)])
    print(table(["text tokens", *(GPUS[g] for g in gpus)], rows))

    print("\n### 50 questions: one request vs 50 separate one-question requests (same engine, same GPU)\n")
    rows = []
    for t in TOKENS:
        c = [(ms(new[g].get((t, 1))), ms(new[g].get((t, 50)))) for g in gpus]
        rows.append([f"{t:,}", *(f"{b:,.0f} vs {50 * x:,.0f} ms ({50 * x / b:.0f}×)" if x and b else "—" for x, b in c)])
    print(table(["text tokens", *(GPUS[g] for g in gpus)], rows))

    print("\n### Ranges quoted in the docs\n")
    for g in gpus:
        pairs = [(ms(new[g].get((t, 1))), ms(new[g].get((t, 50)))) for t in TOKENS]
        pairs = [(x, b) for x, b in pairs if x and b]
        up = [o / ms(v) for k, v in new[g].items() if ms(v) and (o := ms(old.get(g, {}).get(k)))]
        ratio, extra, one = [b / x for x, b in pairs], [(b - x) / 49 for x, b in pairs], [50 * x / b for x, b in pairs]
        reps = [r["repeats"] for r in new[g].values()]
        print(
            f"- {GPUS[g]}: {min(up):.1f}–{max(up):.1f}× faster than {n_old}; 50 questions cost {min(ratio):.1f}–{max(ratio):.1f}× one; "
            f"an extra question {min(extra):.0f}–{max(extra):.0f} ms; one 50-question request {min(one):.0f}–{max(one):.0f}× faster "
            f"than 50 requests; samples per cell {min(reps)}–{max(reps)}"
        )
    cold = {g: json.loads((ROOT / f"{a.new}_{g}/bench.json").read_text())["cold_start"] for g in gpus}
    starts = ", ".join(f"{g} {c['load_ms'] / 1e3:.0f} + {c['first_request_ms'] / 1e3:.0f}" for g, c in cold.items())
    print(f"- cold start (load s + first request s): {starts}")


if __name__ == "__main__":
    main()
