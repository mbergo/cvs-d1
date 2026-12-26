# Serving benchmark

- x86_64 / cuda / bfloat16; torch 2.14.0+cu130, transformers 5.17.0; 2026-10-05T08:21:36+0000
- model `Qwen/Qwen3.5-4B` @ `851bf6e806` (shared-prefix tree, forward only: text once per request, each question once, then each candidate), adapter/checkpoint `weights/cvs_d1_4b_vision`, prompt `challenger-state-first-v1`
- batching: max_batch_tokens=16384 (padded), max_batch_size=None; warmup 1; samples per row in the `n` column (up to 20, at least 3, ~60 s budget per row)
- cold start: load 6049 ms + first request (3 pairs) 870 ms
- e2e = parse + tokenize + forward + result assembly; model = forward passes incl. device sync

| state tok | questions | cand | type | pairs | state encodes | tokens processed | n | e2e p50 ms | e2e p95 ms | model p50 ms | pairs/s | tokens/s | cuda_peak_allocated_mb |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 512 | 1 | 3 | multiclass | 3 | None | 654 | 7 | 89 | 90 | 89 | 33.7 | 7339 | 8223 |
| 512 | 10 | 3 | multiclass | 30 | None | 1528 | 7 | 123 | 124 | 121 | 243.0 | 12378 | 8492 |
| 2048 | 1 | 3 | multiclass | 3 | None | 2190 | 7 | 145 | 145 | 144 | 20.7 | 15110 | 8459 |
| 2048 | 10 | 3 | multiclass | 30 | None | 3064 | 7 | 222 | 222 | 219 | 135.2 | 13813 | 8611 |
| 8192 | 1 | 3 | multiclass | 3 | None | 8333 | 7 | 619 | 620 | 618 | 4.8 | 13465 | 9398 |
| 8192 | 10 | 3 | multiclass | 30 | None | 9207 | 7 | 733 | 737 | 730 | 40.9 | 12554 | 9467 |
| 16384 | 1 | 3 | multiclass | 3 | None | 16526 | 7 | 1312 | 1313 | 1311 | 2.3 | 12600 | 10643 |
| 16384 | 10 | 3 | multiclass | 30 | None | 17400 | 7 | 1415 | 1416 | 1411 | 21.2 | 12299 | 10722 |
| 32000 | 1 | 3 | multiclass | 3 | None | 32142 | 7 | 2720 | 2730 | 2719 | 1.1 | 11817 | 13020 |
| 32000 | 10 | 3 | multiclass | 30 | None | 33016 | 7 | 2854 | 2860 | 2851 | 10.5 | 11567 | 13113 |
| 2048 | 4 | 2 | multiclass | 8 | None | 2377 | 7 | 157 | 158 | 156 | 50.8 | 15095 | 8474 |
| 2048 | 4 | 8 | multiclass | 32 | None | 3001 | 7 | 215 | 216 | 213 | 148.6 | 13938 | 8581 |
| 2048 | 16 | 1 | binary | 16 | None | 2532 | 7 | 172 | 172 | 170 | 93.3 | 14759 | 8485 |
