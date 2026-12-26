# Many questions on one text with cvs-d1 0.4.2: latency, memory and throughput on A10G, L40S and H100

2026-10-05, `cvs-d1 bench` (the default `TreeServer` engine of cvs-d1 0.4.2, `weights/cvs_d1_4b_vision` merged into
Qwen3.5-4B, bf16). One text, 1 / 5 / 10 / 25 / 50 questions with 3 options each, texts of 512 to 32,000 tokens. One request at
a time, in process (parse + tokenize + forward + result assembly; no HTTP or network), p50 over up to 20 warm calls (at
least 3, ~60 s per cell). The same grid as the sweep of 2026-09-30 with cvs-d1 0.4.1
([cvs_d1_4b_qsweep_summary.md](cvs_d1_4b_qsweep_summary.md)), which is the "0.4.1" below. Raw data:
`cvs_d1_4b_qsweep_v042_{a10g,l40s,h100}/bench.json` (+ `bench.md`, `nvidia-smi.txt`). Tables by
`scripts/eval/qsweep_summary.py`. JOURNAL 2026-10-05.

| box | GPU | $/h | time up | cost |
|---|---|---|---|---|
| g5.xlarge, us-east-1 | A10G 24 GB | 1.006 | 39 min | ≈ $0.66 |
| g6e.xlarge, us-east-2 | L40S 48 GB | 1.861 | 16 min | ≈ $0.50 |
| p5.4xlarge spot, us-east-2b | H100 80 GB | 2.874 | 10 min | ≈ $0.47 |

The L40S box also timed image requests (`cvs_d1_4b_qsweep_v042_l40s/time_images.txt`, raw runs in `timing.json`): text with one question 73 ms, one
photo with one yes/no question 97 ms, one photo with five questions 116 ms (136, 163 and 167 ms with 0.4.1). The A10G box
also timed the 8-bit build under the 8 GB-card cap (`reports/engine_2026-10-05/quant_bench`): 2K text 558 ms and 4.8 GiB,
8K 1,767 ms and 5.8 GiB, 16K out of memory at 7.2 GiB as before (824 and 2,941 ms with 0.4.1). The 4-bit build, measured
the same morning (`reports/engine_2026-10-05/quant/4bit/bench`): 454, 1,565 and 3,193 ms at 2K, 8K and 16K (604, 2,559,
7,178 before).

## What it shows

- **One question is 1.3 to 3.8 times faster than with 0.4.1, more on long texts.** At 32,000 tokens: A10G 22.0 → 6.7 s,
  L40S 9.1 → 2.7 s, H100 4.0 → 1.1 s. At 512 tokens: 241 → 158 ms, 145 → 93 ms, 146 → 94 ms.
- **Many questions on a short text did not get faster.** With 25 or 50 questions on a 512 or 2,048-token text, the A10G
  and the L40S are at 1.0 to 1.1 times 0.4.1 (L40S, 512 tokens, 50 questions: 672 ms, 644 before); the H100 is at 1.1 to
  1.3. There the 150 answer branches are most of the work, and their attention still goes through a mask.
- **Extra questions are still cheap.** 50 questions cost 1.4 to 9.1 times one question (the short-text cells are the
  9.1); each extra question 4–10 ms on the H100, 12–22 ms on the L40S, 26–56 ms on the A10G. One 50-question request is 5
  to 36 times faster than 50 one-question requests.
- **Memory follows the text.** The weights take 8 GiB. 50 questions add at most 2.1 GiB allocated (1.4 with 0.4.1: the
  branch mask and the flat rows cost a little more on short texts). Long texts need less than before: a 32K text peaks
  at 12.7–13.3 GiB allocated and 15.5–18.0 reserved (14.2–15.0 and 18.5–21.1 with 0.4.1). Every cell fits on the 24 GB A10G.
- **Throughput inside one request**, 2K text, 1 → 50 questions: 2.3 → 28.9 decisions/s on the A10G, 6.8 → 62.2 on the
  L40S, 10.1 → 150 on the H100.

## Tables

### One request, one question: 0.4.1 and 0.4.2, p50 ms

| text tokens | A10G 0.4.1 | A10G 0.4.2 | A10G faster | L40S 0.4.1 | L40S 0.4.2 | L40S faster | H100 0.4.1 | H100 0.4.2 | H100 faster |
|---|---|---|---|---|---|---|---|---|---|
| 512 | 241 | **158** | 1.5× | 145 | **93** | 1.6× | 146 | **94** | 1.5× |
| 2,048 | 584 | **434** | 1.3× | 243 | **146** | 1.7× | 166 | **99** | 1.7× |
| 8,192 | 2,558 | **1,545** | 1.7× | 1,173 | **624** | 1.9× | 506 | **244** | 2.1× |
| 16,384 | 7,157 | **3,159** | 2.3× | 3,129 | **1,334** | 2.3× | 1,290 | **494** | 2.6× |
| 32,000 | 22,019 | **6,721** | 3.3× | 9,146 | **2,739** | 3.3× | 4,033 | **1,055** | 3.8× |

### Latency, p50 ms, 0.4.2 (one request, one text, 3 options per question)

| GPU | text tokens | 1 q | 5 q | 10 q | 25 q | 50 q | 50 q ÷ 1 q |
|---|---|---|---|---|---|---|---|
| A10G 24 GB | 512 | 158 | 265 | 349 | 711 | 1,444 | 9.1× |
| A10G 24 GB | 2,048 | 434 | 519 | 598 | 1,019 | 1,730 | 4.0× |
| A10G 24 GB | 8,192 | 1,545 | 1,640 | 1,740 | 2,197 | 3,016 | 2.0× |
| A10G 24 GB | 16,384 | 3,159 | 3,264 | 3,392 | 3,959 | 5,112 | 1.6× |
| A10G 24 GB | 32,000 | 6,721 | 6,856 | 7,123 | 7,884 | 9,460 | 1.4× |
| L40S 48 GB | 512 | 93 | 102 | 125 | 305 | 672 | 7.2× |
| L40S 48 GB | 2,048 | 146 | 176 | 225 | 425 | 804 | 5.5× |
| L40S 48 GB | 8,192 | 624 | 666 | 743 | 955 | 1,399 | 2.2× |
| L40S 48 GB | 16,384 | 1,334 | 1,379 | 1,438 | 1,704 | 2,185 | 1.6× |
| L40S 48 GB | 32,000 | 2,739 | 2,770 | 2,860 | 3,214 | 3,829 | 1.4× |
| H100 80 GB | 512 | 94 | 96 | 102 | 146 | 285 | 3.0× |
| H100 80 GB | 2,048 | 99 | 104 | 110 | 188 | 334 | 3.4× |
| H100 80 GB | 8,192 | 244 | 261 | 285 | 379 | 549 | 2.2× |
| H100 80 GB | 16,384 | 494 | 512 | 543 | 661 | 855 | 1.7× |
| H100 80 GB | 32,000 | 1,055 | 1,072 | 1,127 | 1,272 | 1,526 | 1.4× |

### How many times faster than 0.4.1 (same cell)

| GPU | text tokens | 1 q | 5 q | 10 q | 25 q | 50 q |
|---|---|---|---|---|---|---|
| A10G 24 GB | 512 | 1.5× | 1.2× | 1.2× | 1.0× | 1.0× |
| A10G 24 GB | 2,048 | 1.3× | 1.3× | 1.2× | 1.1× | 1.1× |
| A10G 24 GB | 8,192 | 1.7× | 1.6× | 1.6× | 1.6× | 1.5× |
| A10G 24 GB | 16,384 | 2.3× | 2.1× | 2.2× | 1.9× | 1.9× |
| A10G 24 GB | 32,000 | 3.3× | 3.3× | 3.2× | 3.1× | 2.9× |
| L40S 48 GB | 512 | 1.6× | 1.5× | 1.4× | 1.0× | 1.0× |
| L40S 48 GB | 2,048 | 1.7× | 1.5× | 1.3× | 1.1× | 1.1× |
| L40S 48 GB | 8,192 | 1.9× | 1.9× | 1.8× | 1.7× | 1.6× |
| L40S 48 GB | 16,384 | 2.3× | 2.3× | 2.3× | 2.2× | 2.1× |
| L40S 48 GB | 32,000 | 3.3× | 3.4× | 3.3× | 3.2× | 3.0× |
| H100 80 GB | 512 | 1.5× | 1.5× | 1.5× | 1.3× | 1.1× |
| H100 80 GB | 2,048 | 1.7× | 1.7× | 1.7× | 1.3× | 1.2× |
| H100 80 GB | 8,192 | 2.1× | 2.0× | 2.0× | 1.8× | 1.7× |
| H100 80 GB | 16,384 | 2.6× | 2.6× | 2.6× | 2.4× | 2.3× |
| H100 80 GB | 32,000 | 3.8× | 3.8× | 3.7× | 3.6× | 3.4× |

### Decisions per second inside one request (questions ÷ latency)

| GPU | text tokens | 1 q | 5 q | 10 q | 25 q | 50 q |
|---|---|---|---|---|---|---|
| A10G 24 GB | 512 | 6.3 | 18.8 | 28.7 | 35.2 | 34.6 |
| A10G 24 GB | 2,048 | 2.3 | 9.6 | 16.7 | 24.5 | 28.9 |
| A10G 24 GB | 8,192 | 0.65 | 3 | 5.7 | 11.4 | 16.6 |
| A10G 24 GB | 16,384 | 0.32 | 1.5 | 2.9 | 6.3 | 9.8 |
| A10G 24 GB | 32,000 | 0.15 | 0.73 | 1.4 | 3.2 | 5.3 |
| L40S 48 GB | 512 | 10.7 | 48.9 | 79.9 | 82.0 | 74.4 |
| L40S 48 GB | 2,048 | 6.8 | 28.5 | 44.5 | 58.8 | 62.2 |
| L40S 48 GB | 8,192 | 1.6 | 7.5 | 13.5 | 26.2 | 35.7 |
| L40S 48 GB | 16,384 | 0.75 | 3.6 | 7 | 14.7 | 22.9 |
| L40S 48 GB | 32,000 | 0.37 | 1.8 | 3.5 | 7.8 | 13.1 |
| H100 80 GB | 512 | 10.6 | 51.9 | 98.2 | 171.3 | 175.3 |
| H100 80 GB | 2,048 | 10.1 | 47.9 | 90.6 | 132.9 | 149.5 |
| H100 80 GB | 8,192 | 4.1 | 19.1 | 35.1 | 66.0 | 91.1 |
| H100 80 GB | 16,384 | 2 | 9.8 | 18.4 | 37.8 | 58.5 |
| H100 80 GB | 32,000 | 0.95 | 4.7 | 8.9 | 19.7 | 32.8 |

### Peak GPU memory, GiB: allocated by tensors / reserved by PyTorch, largest of the GPUs (0.4.1 in brackets)

| text tokens | 1 q | 5 q | 10 q | 25 q | 50 q |
|---|---|---|---|---|---|
| 512 | 8.1 / 8.1 (8.1 / 8.1) | 8.3 / 8.6 (8.3 / 8.6) | 8.4 / 8.5 (8.4 / 8.6) | 9.1 / 9.2 (8.7 / 8.8) | 10.2 / 10.3 (9.4 / 9.8) |
| 2,048 | 8.3 / 8.5 (8.3 / 8.5) | 8.3 / 8.7 (8.3 / 8.5) | 8.4 / 8.7 (8.3 / 8.6) | 9.2 / 9.4 (8.7 / 9.0) | 10.3 / 10.5 (9.5 / 9.7) |
| 8,192 | 9.2 / 9.9 (9.4 / 9.8) | 9.2 / 10.2 (9.4 / 10.0) | 9.3 / 10.3 (9.4 / 10.0) | 9.7 / 10.3 (9.4 / 10.9) | 10.8 / 11.6 (9.7 / 11.3) |
| 16,384 | 10.4 / 11.9 (10.9 / 13.2) | 10.4 / 12.3 (10.9 / 13.2) | 10.5 / 12.4 (10.9 / 12.7) | 10.6 / 13.0 (11.0 / 13.6) | 11.4 / 12.7 (11.1 / 13.9) |
| 32,000 | 12.7 / 15.5 (14.2 / 20.2) | 12.8 / 16.3 (14.3 / 20.3) | 12.8 / 16.4 (14.2 / 18.5) | 13.0 / 17.0 (15.0 / 21.1) | 13.3 / 18.0 (14.5 / 19.5) |

### Extra time per added question, ms ((50 q − 1 q) ÷ 49)

| text tokens | A10G 24 GB | L40S 48 GB | H100 80 GB |
|---|---|---|---|
| 512 | 26.2 | 11.8 | 3.9 |
| 2,048 | 26.4 | 13.4 | 4.8 |
| 8,192 | 30.0 | 15.8 | 6.2 |
| 16,384 | 39.8 | 17.4 | 7.4 |
| 32,000 | 55.9 | 22.2 | 9.6 |

### 50 questions: one request vs 50 separate one-question requests (same engine, same GPU)

| text tokens | A10G 24 GB | L40S 48 GB | H100 80 GB |
|---|---|---|---|
| 512 | 1,444 vs 7,903 ms (5×) | 672 vs 4,659 ms (7×) | 285 vs 4,723 ms (17×) |
| 2,048 | 1,730 vs 21,724 ms (13×) | 804 vs 7,318 ms (9×) | 334 vs 4,961 ms (15×) |
| 8,192 | 3,016 vs 77,263 ms (26×) | 1,399 vs 31,220 ms (22×) | 549 vs 12,216 ms (22×) |
| 16,384 | 5,112 vs 157,965 ms (31×) | 2,185 vs 66,698 ms (31×) | 855 vs 24,708 ms (29×) |
| 32,000 | 9,460 vs 336,067 ms (36×) | 3,829 vs 136,974 ms (36×) | 1,526 vs 52,763 ms (35×) |

The three extra rows of the default grid (2K text: 4 questions × 2 or 8 options, 16 yes/no questions) are in each
`bench.md`: 16 yes/no questions take 482 / 174 / 87 ms on A10G / L40S / H100 (627 / 270 / 174 with 0.4.1).

## Limits

- Synthetic text (a repeated support-ticket paragraph) and synthetic questions; 3 options per question. Latency depends
  on token counts, not wording, but real prompts differ in length.
- One request at a time. Concurrent requests batched together are in `reports/engine_2026-10-05/README.md` (eval2 with 4
  requests in flight: 167 → 100 s on an L40S).
- The 0.4.1 numbers were measured on 2026-09-30 on other boxes of the same instance types.
- Memory: "allocated" is `torch.cuda.max_memory_allocated`, "reserved" what PyTorch's caching allocator held (the part
  that must fit on the card). The CUDA context (≈ 0.5 GiB) comes on top of both.
- Samples per cell: 20 on the H100, 16–20 on the L40S, 7–20 on the A10G (7–9 at 32K).
- Training texts went up to 16K tokens, so 32K is timed here but its accuracy is not validated.
- Cold start, not in the tables: loading 116–131 s on these fresh disks, then the first request 30–70 s (kernel
  compilation). `cvs-d1 serve` sends warm-up requests before it answers `/health`.

## Reproduce

```bash
uv sync --extra serve --extra gpu
uv run cvs-d1 bench --lengths 512,2048,8192,16384,32000 --questions 1,5,10,25,50 --out reports/bench/<name>
uv run python scripts/eval/qsweep_summary.py --new <prefix> --old cvs_d1_4b_qsweep
```
