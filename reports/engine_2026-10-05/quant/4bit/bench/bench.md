# Serving benchmark

- x86_64 / cuda / bfloat16; torch 2.14.0+cu130, transformers 5.17.0; 2026-10-05T18:42:17+0000
- model `Qwen/Qwen3.5-4B` @ `851bf6e806` (shared-prefix tree, forward only: text once per request, each question once, then each candidate), adapter/checkpoint `weights/cvs_d1_4b_vision`, prompt `challenger-state-first-v1`
- batching: max_batch_tokens=4096 (padded), max_batch_size=None; warmup 1; samples per row in the `n` column (up to 20, at least 3, ~60 s budget per row)
- cold start: load 8543 ms + first request (3 pairs) 1183 ms
- e2e = parse + tokenize + forward + result assembly; model = forward passes incl. device sync

| state tok | questions | cand | type | pairs | state encodes | tokens processed | n | e2e p50 ms | e2e p95 ms | model p50 ms | pairs/s | tokens/s | cuda_peak_allocated_mb |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 2048 | 1 | 3 | multiclass | 3 | None | 2190 | 5 | 454 | 454 | 453 | 6.6 | 4825 | 3511 |
| 2048 | 10 | 3 | multiclass | 30 | None | 3064 | 5 | 616 | 618 | 613 | 48.7 | 4971 | 3663 |
| 8192 | 1 | 3 | multiclass | 3 | None | 8333 | 5 | 1565 | 1565 | 1564 | 1.9 | 5325 | 4447 |
| 8192 | 10 | 3 | multiclass | 30 | None | 9207 | 5 | 1758 | 1758 | 1754 | 17.1 | 5238 | 4519 |
| 16384 | 1 | 3 | multiclass | 3 | None | 16526 | 5 | 3193 | 3193 | 3192 | 0.9 | 5176 | 5694 |
| 16384 | 10 | 3 | multiclass | 30 | None | 17400 | 5 | 3428 | 3429 | 3424 | 8.8 | 5076 | 5773 |
| 2048 | 4 | 2 | multiclass | 8 | None | 2377 | 5 | 487 | 487 | 486 | 16.4 | 4883 | 3525 |
| 2048 | 4 | 8 | multiclass | 32 | None | 3001 | 5 | 601 | 601 | 597 | 53.3 | 4997 | 3633 |
| 2048 | 16 | 1 | binary | 16 | None | 2532 | 5 | 501 | 501 | 499 | 31.9 | 5054 | 3537 |
