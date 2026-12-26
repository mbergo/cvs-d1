# Serving benchmark

- x86_64 / cuda / bfloat16; torch 2.14.0+cu130, transformers 5.17.0; 2026-10-06T00:05:18+0000
- model `Qwen/Qwen3.5-4B` @ `851bf6e806` (shared-prefix tree, forward only: text once per request, each question once, then each candidate), adapter/checkpoint `weights/cvs_d1_4b_vision`, prompt `challenger-state-first-v1`
- batching: max_batch_tokens=16384 (padded), max_batch_size=None; warmup 1; samples per row in the `n` column (up to 20, at least 3, ~60 s budget per row)
- cold start: load 115693 ms + first request (3 pairs) 29752 ms
- e2e = parse + tokenize + forward + result assembly; model = forward passes incl. device sync

| state tok | questions | cand | type | pairs | state encodes | tokens processed | n | e2e p50 ms | e2e p95 ms | model p50 ms | pairs/s | tokens/s | cuda_peak_allocated_mb |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 512 | 1 | 3 | multiclass | 3 | None | 654 | 20 | 93 | 94 | 93 | 32.2 | 7018 | 8223 |
| 512 | 5 | 3 | multiclass | 15 | None | 1042 | 20 | 102 | 103 | 100 | 146.8 | 10195 | 8524 |
| 512 | 10 | 3 | multiclass | 30 | None | 1528 | 20 | 125 | 126 | 121 | 239.7 | 12206 | 8621 |
| 512 | 25 | 3 | multiclass | 75 | None | 2998 | 20 | 305 | 305 | 296 | 245.9 | 9828 | 9272 |
| 512 | 50 | 3 | multiclass | 150 | None | 5448 | 20 | 672 | 676 | 654 | 223.3 | 8112 | 10389 |
| 2048 | 1 | 3 | multiclass | 3 | None | 2190 | 20 | 146 | 147 | 146 | 20.5 | 14963 | 8459 |
| 2048 | 5 | 3 | multiclass | 15 | None | 2578 | 20 | 176 | 176 | 173 | 85.5 | 14689 | 8488 |
| 2048 | 10 | 3 | multiclass | 30 | None | 3064 | 20 | 225 | 225 | 221 | 133.5 | 13638 | 8611 |
| 2048 | 25 | 3 | multiclass | 75 | None | 4534 | 20 | 425 | 426 | 416 | 176.4 | 10663 | 9394 |
| 2048 | 50 | 3 | multiclass | 150 | None | 6984 | 20 | 804 | 845 | 786 | 186.6 | 8687 | 10514 |
| 8192 | 1 | 3 | multiclass | 3 | None | 8333 | 20 | 624 | 626 | 623 | 4.8 | 13346 | 9398 |
| 8192 | 5 | 3 | multiclass | 15 | None | 8721 | 20 | 666 | 667 | 663 | 22.5 | 13101 | 9428 |
| 8192 | 10 | 3 | multiclass | 30 | None | 9207 | 20 | 743 | 744 | 738 | 40.4 | 12393 | 9467 |
| 8192 | 25 | 3 | multiclass | 75 | None | 10677 | 20 | 955 | 956 | 945 | 78.6 | 11185 | 9888 |
| 8192 | 50 | 3 | multiclass | 150 | None | 13127 | 20 | 1399 | 1402 | 1381 | 107.2 | 9384 | 11020 |
| 16384 | 1 | 3 | multiclass | 3 | None | 16526 | 20 | 1334 | 1338 | 1333 | 2.2 | 12389 | 10643 |
| 16384 | 5 | 3 | multiclass | 15 | None | 16914 | 20 | 1379 | 1382 | 1376 | 10.9 | 12267 | 10676 |
| 16384 | 10 | 3 | multiclass | 30 | None | 17400 | 20 | 1438 | 1445 | 1433 | 20.9 | 12096 | 10722 |
| 16384 | 25 | 3 | multiclass | 75 | None | 18870 | 20 | 1704 | 1706 | 1693 | 44.0 | 11076 | 10865 |
| 16384 | 50 | 3 | multiclass | 150 | None | 21320 | 20 | 2185 | 2198 | 2166 | 68.6 | 9756 | 11694 |
| 32000 | 1 | 3 | multiclass | 3 | None | 32142 | 20 | 2739 | 2819 | 2738 | 1.1 | 11733 | 13020 |
| 32000 | 5 | 3 | multiclass | 15 | None | 32530 | 20 | 2770 | 2774 | 2766 | 5.4 | 11745 | 13060 |
| 32000 | 10 | 3 | multiclass | 30 | None | 33016 | 20 | 2860 | 2866 | 2855 | 10.5 | 11543 | 13113 |
| 32000 | 25 | 3 | multiclass | 75 | None | 34486 | 19 | 3214 | 3238 | 3202 | 23.3 | 10730 | 13278 |
| 32000 | 50 | 3 | multiclass | 150 | None | 36936 | 16 | 3829 | 3882 | 3810 | 39.2 | 9646 | 13562 |
| 2048 | 4 | 2 | multiclass | 8 | None | 2377 | 20 | 161 | 161 | 159 | 49.8 | 14787 | 8474 |
| 2048 | 4 | 8 | multiclass | 32 | None | 3001 | 20 | 219 | 221 | 215 | 145.9 | 13679 | 8581 |
| 2048 | 16 | 1 | binary | 16 | None | 2532 | 20 | 174 | 175 | 172 | 91.8 | 14526 | 8485 |
