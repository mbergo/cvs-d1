# A faster `TreeServer`, same answers (2026-10-05)

`src/cvs_d1/engine/tree.py` rewritten without retraining: the released adapter (`weights/cvs_d1_4b_vision`), the same token
ids, the same math up to kernel rounding. One L40S (g6e.xlarge, us-east-2, `i-06b85383950c3b8f1`), 1 h 26 min, ≈ $2.66.
Released as **cvs-d1 0.4.2** ("released engine" below is 0.4.1). Motivation and the comparison with jpt-4b and decider-4b:
[`reports/competitors/jpt_decider_teardown.md`](../competitors/jpt_decider_teardown.md).

## Result

**The competitors' protocol** (`cvs-d1 serve`, eval2 and eval_llm through Jev's request shape, 4 requests in flight, the
same box for both engines, two passes each; `http/`):

| | released engine (0.4.1) | new engine | |
|---|---|---|---|
| eval2, 1,991 questions | 167 s, 169 s | **100 s, 101 s** | −40 % |
| eval_llm, 946 questions | 68 s, 68 s | **41 s, 42 s** | −39 % |
| accuracy through those requests, eval2 / eval_llm | 94.78 / 90.59 | 94.68 / 90.80 | 2 / 0 and 1 / 3 questions, p = 0.5 and 0.62 |

For reference, the same protocol on 2026-09-30 (another g6e.xlarge): jpt-4b 90 s, kev-4b 109, decider-4b 145, Mica 162,
Plumb 471, imajev 489, openjev 753.

**One request at a time** (`cvs-d1 bench`, in process, p50, 3 options per question; released = the 2026-09-30 sweep on
another g6e.xlarge, `reports/bench/cvs_d1_4b_qsweep_l40s`; new = `reports/bench/cvs_d1_4b_flat_l40s`):

| text tokens | questions | released | new | faster | peak GPU memory reserved, GiB |
|---|---|---|---|---|---|
| 512 | 1 | 145 ms | 89 ms | 1.6× | 8.1 → 8.1 |
| 512 | 10 | 179 ms | 123 ms | 1.5× | 8.6 → 8.4 |
| 2,048 | 1 | 243 ms | 145 ms | 1.7× | 8.5 → 8.5 |
| 2,048 | 10 | 300 ms | 222 ms | 1.4× | 8.5 → 8.7 |
| 8,192 | 1 | 1,173 ms | 619 ms | 1.9× | 9.7 → 9.9 |
| 8,192 | 10 | 1,328 ms | 733 ms | 1.8× | 10.0 → 10.3 |
| 16,384 | 1 | 3,129 ms | 1,312 ms | 2.4× | 13.2 → 11.8 |
| 16,384 | 10 | 3,340 ms | 1,415 ms | 2.4× | 12.7 → 12.4 |
| 32,000 | 1 | 9,146 ms | 2,720 ms | 3.4× | 20.2 → 15.5 |
| 32,000 | 10 | 9,478 ms | 2,854 ms | 3.3× | 18.5 → 16.4 |

Throughput is now 12–15 K tokens/s from 2 K to 32 K tokens (11.8 K at 32 K); it fell to 3.5 K at 32 K before.

**Accuracy of the release adapter, native evaluation** (`cvs-d1 eval`; paired with the 0.4.1 engine's reports
`reports/engine_0.4.1/`, and for the dev benchmark with the release's own `reports/images_v1/test`):

| set | n | released engine | new engine | only released right / only new right | p | largest probability change |
|---|---|---|---|---|---|---|
| eval2 | 1,991 | 96.08 | 96.18 | 1 / 3 | 0.62 | 0.048 |
| eval_llm | 946 | 92.60 | 92.60 | 0 / 0 | 1 | 0.039 |
| images | 2,002 | 90.51 | 90.46 | 1 / 0 | 1 | 0.022 |
| dev benchmark | 3,471 | 84.07 | 83.98 | 6 / 3 | 0.51 | 0.026 |

The differences are near-ties that flip with rounding. The released engine does the same to itself: scoring the same
1,793 decisions 4 or 16 requests per forward instead of 1 changes 3 and 4 of them; the new engine differs from it on 3 to 4.

## What changed, step by step

`scripts/eval/engine_bench.py` loads several versions of `tree.py` on one model and replays every second eval2 request
(324 requests, 552,853 tokens, 1,793 decisions) through `TreeServer.score_requests`; `logs/bench*.json`.

| step | 1 request per forward | 4 per forward | tiny request (one yes/no question, a one-sentence text) |
|---|---|---|---|
| released engine | 82.3 s | 85.0 s | 134 ms |
| 1. attention over the text without the T × T mask | 71.3 | 73.0 | 135 |
| 2. one flat row of real tokens; projections once per token; a yes/no question is one segment | 66.9 | 63.4 | 87 |
| 3. DeltaNet: everything per token once on the flat row, only the recurrence per level | 53.9 | 53.3 | 73 |
| 4. outputs written in place; norms without fp32 copies | **51.4** | **49.5** | **73** |
| change | −38 % | −42 % | −46 % |

With 16 requests per forward: 92.3 → 52.1 s.

1. **Attention.** The text attends causally, like any sequence: one call on the fast kernel, no mask tensor. Only branch
   tokens need a mask (their text and their ancestors), [branch tokens × row] instead of [row × row]. Building the old mask
   on the CPU was 10 % of the time on these requests (9.6 of 91.8 s, synchronized profile) and most of a long request.
2. **Flat row.** Hidden states are [real tokens, d], tree after tree. Norms, MLPs and projections never see padding.
   Attention pads to rows, and the DeltaNet kernel to each level's longest segment, by pointing at one zero row.
3. **DeltaNet.** The profile of step 2 showed the Gated DeltaNet path at 63 % of the time, two thirds of it not the kernel:
   gathers, masks, the convolution, normalization and copies repeated per level on padded segments (`logs/` and below).
   Now the convolution runs once over the flat row as if it were one sequence, and the first three tokens of each segment
   are corrected with their path's predecessors; q and k are normalized once, before the key heads are repeated; a level
   only gathers q, k, v, g, beta, runs the kernel from its parents' states and writes the outputs back.
4. **Norms.** `Qwen3_5RMSNorm` and `Qwen3_5RMSNormGated` take the mean square from a reduction instead of an fp32 copy of
   the input and of its square: 5–6 % of the time; in bf16 one rounding step on 0.01 % of the values.

Line profile of the DeltaNet path after step 2 (162 requests, one per forward, synchronized; 26.5 s in these sections of a
34.3 s unprofiled run): kernel 30 % (roots 11 %, deeper levels 19 %), q / k normalization 11 %, projections 9 %, writing
outputs back 9 %, output norm 8 %, convolution input 6 %, convolution 5 %, repeating key heads 5 %, padding to a batch
bucket 4 %, g and beta 4 %, gather and mask 3 %, activation and mask 3 %, output projection 3 %.

Where the time is now (4 per forward, synchronized, 52.9 s): DeltaNet 28.3 s (kernel 10.0), MLPs 13.2, attention 6.5,
norms and the rest of the forward 2.7, tokenizer 1.1, index tensors 1.0.

## What did not help, and what is left

- **More requests per forward** than about 4 does not help on mixed lengths (16: 52.1 s vs 49.5): attention and the kernel
  still pad to the longest. Choosing which requests share a forward by length is the next lever for throughput.
- **The DeltaNet kernel** (fla, Triton) is the largest single item left. A call costs about 0.65 ms whatever its size
  (the deeper levels cost more than the roots, which hold most tokens), 72 calls per forward.
- cuDNN refuses the channels-last form of the flat convolution on this box (`CUDNN_STATUS_SUBLIBRARY_LOADING_FAILED`);
  four shifted multiply-adds are no faster than `conv1d` (8 K tokens: 3.4 vs 2.4 ms).
- The estimate I made before profiling (teardown report: 42 % per-token matrix products, 31 % fixed, 23 % mask) was wrong
  about the middle: MLPs were 15 %; the DeltaNet path was 58 %.

## Before the release (2026-10-05, commit `e485511`)

- **End to end on a GPU** ([`reports/e2e/2026-10-05`](../e2e/2026-10-05/report.md), `scripts/aws/e2e.py`, g6e.xlarge): **21 of 21**
  checks, with the three fine-tuning jobs (supervised 4.4 min, RLCD 4.0 min, photos 3.2 min). Against the 0.4.1 run
  (`reports/e2e/2026-10-01c`, a g6e.2xlarge): 16 concurrent requests 1.4 → 1.2 s; mixed bursts over 4K tokens 214 → 137 ms
  per 1K tokens (slowest 261 → 146); photos 308 → 217 ms per request.
- **Quantized weights under the 8 GB-card cap** (`quant/`, the setup of `scripts/eval/quant_box.sh`: A10G, 7.2 GiB,
  `--max-batch-tokens 4096`; paired with `reports/quant/`):

  | weights | set | n | 2026-10-01 engine | 0.4.2 | only old right / only new right |
  |---|---|---|---|---|---|
  | 4-bit | eval_llm | 946 | 91.97 | 91.86 | 1 / 0 |
  | 4-bit | compact challenge | 720 | 100.00 | 100.00 | 0 / 0 |
  | 8-bit | compact challenge | 720 | 100.00 | 100.00 | 0 / 0 |

  4-bit, one question, p50 and peak memory allocated: 2K tokens 604 → 454 ms (3,533 → 3,511 MiB), 8K 2,559 → 1,565 ms
  (4,609 → 4,447), 16K 7,178 → 3,193 ms (6,157 → 5,694).
- Cost of the two checks: ≈ $0.74 + ≈ $0.52.

## After the release: the question sweep on three GPUs (2026-10-05, cvs-d1 0.4.2)

The sweep of 2026-09-30 again (`cvs-d1 bench`, 1 to 50 questions on one text of 512 to 32,000 tokens) on an A10G, an L40S
and an H100: [`reports/bench/cvs_d1_4b_qsweep_v042_summary.md`](../bench/cvs_d1_4b_qsweep_v042_summary.md), tables by
`scripts/eval/qsweep_summary.py`. One question, p50:

| text tokens | A10G 0.4.1 | A10G 0.4.2 | L40S 0.4.1 | L40S 0.4.2 | H100 0.4.1 | H100 0.4.2 |
|---|---|---|---|---|---|---|
| 512 | 241 ms | **158 ms** | 145 ms | **93 ms** | 146 ms | **94 ms** |
| 2,048 | 584 | **434** | 243 | **146** | 166 | **99** |
| 8,192 | 2,558 | **1,545** | 1,173 | **624** | 506 | **244** |
| 16,384 | 7,157 | **3,159** | 3,129 | **1,334** | 1,290 | **494** |
| 32,000 | 22,019 | **6,721** | 9,146 | **2,739** | 4,033 | **1,055** |

- 1.3–3.8× faster with one question. **With 25 or 50 questions on a text of 2K tokens or less it is no faster on the A10G
  and the L40S** (1.0–1.1×; L40S 512 tokens × 50 questions 672 ms vs 644; H100 1.1–1.3×): the 150 answer branches are most
  of the tokens there and their attention still goes through a [branch × row] mask.
- Memory: a 32K text reserves 15.5–18.0 GiB (18.5–21.1 before); 50 questions on a short text allocate 10.2 GiB (9.4 before).
- Images on the L40S (`scripts/eval/time_images.py`): text with one question 73 ms, a photo with one question 97 ms, a
  photo with five questions 116 ms (136, 163, 167 with 0.4.1).
- Quantized builds on the A10G under the 7.2 GiB cap, one question at 2K / 8K / 16K: 4-bit 454 / 1,565 / 3,193 ms
  (604 / 2,559 / 7,178), 8-bit 558 / 1,767 ms and out of memory at 16K as before (824 / 2,941) (`quant/4bit/bench`,
  `quant_bench/quant_8bit`).
- Cost: A10G 39 min ≈ $0.66, L40S 16 min ≈ $0.50, H100 spot 10 min ≈ $0.47.

## Checks

- `tests/engine/test_tree.py`, `test_tree_image.py`: tree scores and gradients equal standalone sequences on a tiny
  random model (fp32), with a text longer than another tree's whole row. The gradient tolerance is now 5e-4 of the largest
  gradient (measured 7e-5 to 9e-5: the norms' reduction; a wrong path is O(1)).
- 106 CPU tests pass. Training uses the same `score()`, so it gets the same engine.
