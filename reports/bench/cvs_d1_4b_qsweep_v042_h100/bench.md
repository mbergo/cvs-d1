# Serving benchmark

- x86_64 / cuda / bfloat16; torch 2.14.0+cu130, transformers 5.17.0; 2026-10-05T23:59:21+0000
- model `Qwen/Qwen3.5-4B` @ `851bf6e806` (shared-prefix tree, forward only: text once per request, each question once, then each candidate), adapter/checkpoint `weights/cvs_d1_4b_vision`, prompt `challenger-state-first-v1`
- batching: max_batch_tokens=16384 (padded), max_batch_size=None; warmup 1; samples per row in the `n` column (up to 20, at least 3, ~60 s budget per row)
- cold start: load 130977 ms + first request (3 pairs) 38720 ms
- e2e = parse + tokenize + forward + result assembly; model = forward passes incl. device sync

| state tok | questions | cand | type | pairs | state encodes | tokens processed | n | e2e p50 ms | e2e p95 ms | model p50 ms | pairs/s | tokens/s | cuda_peak_allocated_mb |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 512 | 1 | 3 | multiclass | 3 | None | 654 | 20 | 94 | 95 | 94 | 31.8 | 6924 | 8246 |
| 512 | 5 | 3 | multiclass | 15 | None | 1042 | 20 | 96 | 98 | 94 | 155.7 | 10819 | 8548 |
| 512 | 10 | 3 | multiclass | 30 | None | 1528 | 20 | 102 | 102 | 98 | 294.6 | 15005 | 8645 |
| 512 | 25 | 3 | multiclass | 75 | None | 2998 | 20 | 146 | 146 | 137 | 513.8 | 20540 | 9295 |
| 512 | 50 | 3 | multiclass | 150 | None | 5448 | 20 | 285 | 295 | 268 | 526.0 | 19104 | 10412 |
| 2048 | 1 | 3 | multiclass | 3 | None | 2190 | 20 | 99 | 100 | 99 | 30.2 | 22071 | 8483 |
| 2048 | 5 | 3 | multiclass | 15 | None | 2578 | 20 | 104 | 105 | 102 | 143.7 | 24693 | 8512 |
| 2048 | 10 | 3 | multiclass | 30 | None | 3064 | 20 | 110 | 111 | 107 | 271.8 | 27756 | 8635 |
| 2048 | 25 | 3 | multiclass | 75 | None | 4534 | 20 | 188 | 188 | 179 | 398.7 | 24105 | 9418 |
| 2048 | 50 | 3 | multiclass | 150 | None | 6984 | 20 | 334 | 335 | 317 | 448.4 | 20879 | 10537 |
| 8192 | 1 | 3 | multiclass | 3 | None | 8333 | 20 | 244 | 244 | 244 | 12.3 | 34106 | 9422 |
| 8192 | 5 | 3 | multiclass | 15 | None | 8721 | 20 | 261 | 261 | 259 | 57.4 | 33397 | 9452 |
| 8192 | 10 | 3 | multiclass | 30 | None | 9207 | 20 | 285 | 285 | 281 | 105.4 | 32349 | 9492 |
| 8192 | 25 | 3 | multiclass | 75 | None | 10677 | 20 | 379 | 379 | 369 | 197.9 | 28174 | 9911 |
| 8192 | 50 | 3 | multiclass | 150 | None | 13127 | 20 | 549 | 563 | 531 | 273.3 | 23914 | 11045 |
| 16384 | 1 | 3 | multiclass | 3 | None | 16526 | 20 | 494 | 495 | 493 | 6.1 | 33443 | 10667 |
| 16384 | 5 | 3 | multiclass | 15 | None | 16914 | 20 | 512 | 513 | 509 | 29.3 | 33042 | 10700 |
| 16384 | 10 | 3 | multiclass | 30 | None | 17400 | 20 | 543 | 543 | 538 | 55.3 | 32072 | 10745 |
| 16384 | 25 | 3 | multiclass | 75 | None | 18870 | 20 | 661 | 663 | 651 | 113.5 | 28546 | 10888 |
| 16384 | 50 | 3 | multiclass | 150 | None | 21320 | 20 | 855 | 856 | 836 | 175.4 | 24937 | 11718 |
| 32000 | 1 | 3 | multiclass | 3 | None | 32142 | 20 | 1055 | 1057 | 1054 | 2.8 | 30459 | 13044 |
| 32000 | 5 | 3 | multiclass | 15 | None | 32530 | 20 | 1072 | 1073 | 1069 | 14.0 | 30352 | 13084 |
| 32000 | 10 | 3 | multiclass | 30 | None | 33016 | 20 | 1127 | 1129 | 1122 | 26.6 | 29289 | 13137 |
| 32000 | 25 | 3 | multiclass | 75 | None | 34486 | 20 | 1272 | 1275 | 1261 | 59.0 | 27120 | 13302 |
| 32000 | 50 | 3 | multiclass | 150 | None | 36936 | 20 | 1526 | 1528 | 1507 | 98.3 | 24206 | 13587 |
| 2048 | 4 | 2 | multiclass | 8 | None | 2377 | 20 | 101 | 101 | 100 | 79.4 | 23585 | 8498 |
| 2048 | 4 | 8 | multiclass | 32 | None | 3001 | 20 | 110 | 110 | 107 | 291.2 | 27308 | 8605 |
| 2048 | 16 | 1 | binary | 16 | None | 2532 | 20 | 87 | 88 | 85 | 183.1 | 28975 | 8509 |
