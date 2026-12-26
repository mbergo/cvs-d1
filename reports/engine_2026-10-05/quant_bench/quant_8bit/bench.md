# Serving benchmark

- x86_64 / cuda / bfloat16; torch 2.14.0+cu130, transformers 5.17.0; 2026-10-06T00:28:37+0000
- model `Qwen/Qwen3.5-4B` @ `851bf6e806` (shared-prefix tree, forward only: text once per request, each question once, then each candidate), adapter/checkpoint `weights/cvs_d1_4b_vision`, prompt `challenger-state-first-v1`
- batching: max_batch_tokens=4096 (padded), max_batch_size=None; warmup 1; samples per row in the `n` column (up to 20, at least 3, ~60 s budget per row)
- cold start: load 251270 ms + first request (3 pairs) 18254 ms
- e2e = parse + tokenize + forward + result assembly; model = forward passes incl. device sync

| state tok | questions | cand | type | pairs | state encodes | tokens processed | n | e2e p50 ms | e2e p95 ms | model p50 ms | pairs/s | tokens/s | cuda_peak_allocated_mb |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 2048 | 1 | 3 | multiclass | 3 | None | 2190 | 5 | 558 | 559 | 557 | 5.4 | 3924 | 4964 |
| 2048 | 10 | 3 | multiclass | 30 | None | 3064 | 5 | 744 | 747 | 741 | 40.3 | 4116 | 5123 |
| 8192 | 1 | 3 | multiclass | 3 | None | 8333 | 5 | 1767 | 1768 | 1766 | 1.7 | 4716 | 5902 |
| 8192 | 10 | 3 | multiclass | 30 | None | 9207 | 5 | 1996 | 2003 | 1992 | 15.0 | 4613 | 5974 |
| 16384 | 1 | 3 | multiclass | out of GPU memory |
| 16384 | 10 | 3 | multiclass | out of GPU memory |
| 2048 | 4 | 2 | multiclass | 8 | None | 2377 | 5 | 601 | 602 | 599 | 13.3 | 3958 | 4978 |
| 2048 | 4 | 8 | multiclass | 32 | None | 3001 | 5 | 728 | 728 | 725 | 43.9 | 4121 | 5091 |
| 2048 | 16 | 1 | binary | 16 | None | 2532 | 5 | 614 | 615 | 611 | 26.1 | 4127 | 4989 |
