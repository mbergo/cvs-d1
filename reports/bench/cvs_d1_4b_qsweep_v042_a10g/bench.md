# Serving benchmark

- x86_64 / cuda / bfloat16; torch 2.14.0+cu130, transformers 5.17.0; 2026-10-06T00:13:38+0000
- model `Qwen/Qwen3.5-4B` @ `851bf6e806` (shared-prefix tree, forward only: text once per request, each question once, then each candidate), adapter/checkpoint `weights/cvs_d1_4b_vision`, prompt `challenger-state-first-v1`
- batching: max_batch_tokens=16384 (padded), max_batch_size=None; warmup 1; samples per row in the `n` column (up to 20, at least 3, ~60 s budget per row)
- cold start: load 120713 ms + first request (3 pairs) 69812 ms
- e2e = parse + tokenize + forward + result assembly; model = forward passes incl. device sync

| state tok | questions | cand | type | pairs | state encodes | tokens processed | n | e2e p50 ms | e2e p95 ms | model p50 ms | pairs/s | tokens/s | cuda_peak_allocated_mb |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 512 | 1 | 3 | multiclass | 3 | None | 654 | 20 | 158 | 158 | 157 | 19.0 | 4138 | 8223 |
| 512 | 5 | 3 | multiclass | 15 | None | 1042 | 20 | 265 | 266 | 263 | 56.5 | 3925 | 8524 |
| 512 | 10 | 3 | multiclass | 30 | None | 1528 | 20 | 349 | 349 | 344 | 86.0 | 4381 | 8621 |
| 512 | 25 | 3 | multiclass | 75 | None | 2998 | 20 | 711 | 712 | 701 | 105.5 | 4216 | 9272 |
| 512 | 50 | 3 | multiclass | 150 | None | 5448 | 20 | 1444 | 1450 | 1425 | 103.9 | 3773 | 10389 |
| 2048 | 1 | 3 | multiclass | 3 | None | 2190 | 20 | 434 | 435 | 434 | 6.9 | 5040 | 8459 |
| 2048 | 5 | 3 | multiclass | 15 | None | 2578 | 20 | 519 | 519 | 516 | 28.9 | 4969 | 8488 |
| 2048 | 10 | 3 | multiclass | 30 | None | 3064 | 20 | 598 | 599 | 594 | 50.1 | 5120 | 8611 |
| 2048 | 25 | 3 | multiclass | 75 | None | 4534 | 20 | 1019 | 1020 | 1009 | 73.6 | 4448 | 9394 |
| 2048 | 50 | 3 | multiclass | 150 | None | 6984 | 20 | 1730 | 1731 | 1710 | 86.7 | 4038 | 10514 |
| 8192 | 1 | 3 | multiclass | 3 | None | 8333 | 20 | 1545 | 1545 | 1544 | 1.9 | 5393 | 9398 |
| 8192 | 5 | 3 | multiclass | 15 | None | 8721 | 20 | 1640 | 1640 | 1637 | 9.1 | 5318 | 9428 |
| 8192 | 10 | 3 | multiclass | 30 | None | 9207 | 20 | 1740 | 1741 | 1735 | 17.2 | 5290 | 9467 |
| 8192 | 25 | 3 | multiclass | 75 | None | 10677 | 20 | 2197 | 2198 | 2186 | 34.1 | 4860 | 9888 |
| 8192 | 50 | 3 | multiclass | 150 | None | 13127 | 20 | 3016 | 3018 | 2996 | 49.7 | 4353 | 11020 |
| 16384 | 1 | 3 | multiclass | 3 | None | 16526 | 19 | 3159 | 3160 | 3158 | 0.9 | 5231 | 10643 |
| 16384 | 5 | 3 | multiclass | 15 | None | 16914 | 19 | 3264 | 3264 | 3261 | 4.6 | 5182 | 10676 |
| 16384 | 10 | 3 | multiclass | 30 | None | 17400 | 18 | 3392 | 3392 | 3387 | 8.8 | 5130 | 10722 |
| 16384 | 25 | 3 | multiclass | 75 | None | 18870 | 16 | 3959 | 3965 | 3948 | 18.9 | 4766 | 10865 |
| 16384 | 50 | 3 | multiclass | 150 | None | 21320 | 12 | 5112 | 5116 | 5091 | 29.3 | 4171 | 11694 |
| 32000 | 1 | 3 | multiclass | 3 | None | 32142 | 9 | 6721 | 6722 | 6720 | 0.4 | 4782 | 13020 |
| 32000 | 5 | 3 | multiclass | 15 | None | 32530 | 9 | 6856 | 6856 | 6852 | 2.2 | 4745 | 13060 |
| 32000 | 10 | 3 | multiclass | 30 | None | 33016 | 9 | 7123 | 7128 | 7117 | 4.2 | 4635 | 13113 |
| 32000 | 25 | 3 | multiclass | 75 | None | 34486 | 8 | 7884 | 7886 | 7872 | 9.5 | 4374 | 13278 |
| 32000 | 50 | 3 | multiclass | 150 | None | 36936 | 7 | 9460 | 9472 | 9439 | 15.9 | 3905 | 13562 |
| 2048 | 4 | 2 | multiclass | 8 | None | 2377 | 20 | 468 | 468 | 466 | 17.1 | 5080 | 8474 |
| 2048 | 4 | 8 | multiclass | 32 | None | 3001 | 20 | 582 | 583 | 578 | 55.0 | 5153 | 8581 |
| 2048 | 16 | 1 | binary | 16 | None | 2532 | 20 | 482 | 482 | 480 | 33.2 | 5249 | 8485 |
