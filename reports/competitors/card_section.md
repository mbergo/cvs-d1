<!-- cvs-d1:comparison:start -->
## Compared with open Jev-like models

Measured with [cvs-d1-4B Vision](https://huggingface.co/Jwuthrich/selfjev-4b-vision), the default release, which continues this adapter; on text the two score within half a point of each other (Text Decisions 96.1 vs 95.7).

*Measured 2026-09-30.* Eight open "Jev-like" decision models from Hugging Face and cvs-d1 were each served with
their card's recommended setup on the same GPU (one NVIDIA L40S) and asked exactly the requests TypeSafe's Jev receives.
A request a model cannot answer counts as wrong. Jev is shown for reference.

**cvs-d1's test suites.** Text Decisions (1,991 questions) and AI Response Review (946), published as
[cvs-d1-decision-bench](https://huggingface.co/datasets/Jwuthrich/selfjev-decision-bench), and photos:

| model | size | images | licence | Text Decisions | AI Response Review | held-out images | Text Decisions time (s) | AI Response Review time (s) |
|---|---|---|---|---|---|---|---|---|
| Jev 1.13 (TypeSafe API, reference) | ? | no | paid API | 97.2 | 92.5 | — | — | — |
| [openjev](https://huggingface.co/openjev/openjev) | 27B | yes | CC-BY-NC-4.0 | 96.8 | 92.6 | 82.6 | 753 | 329 |
| [**cvs-d1-4B Vision**](https://huggingface.co/Jwuthrich/selfjev-4b-vision) | 4B | yes | Apache-2.0 code | 94.7 | 90.7 | 85.1 | 100 | 41 |
| cvs-d1-4B Vision, version 0.4.1 | 4B | yes | Apache-2.0 code | 94.7 | 90.7 | 85.1 | 167 | 68 |
| [Plumb-4B](https://huggingface.co/crh225/plumb-4b) | 4.2B | no | Apache-2.0 | 93.4 | 84.1 | — | 471 | 164 |
| [jpt-4b](https://huggingface.co/kirp/jpt-4b) | 4.5B | yes | CC-BY-NC-4.0 | 92.5 | 85.0 | 83.8 | 90 | 40 |
| [imajev-4b](https://huggingface.co/mohit67890/imajev-4b) | 4B | yes | Apache-2.0 | 91.5 | 84.9 | 85.2 | 489 | 155 |
| [decider-4b](https://huggingface.co/Mapika/decider-4b) | 4.2B | no | Apache-2.0 | 90.8 | 82.8 | — | 145 | 52 |
| [Mica-v0.1-4B](https://huggingface.co/sky7350/Mica-v0.1-4B) | 4.2B | no | Apache-2.0 | 89.6 ² | 84.1 ² | — | 162 | 69 |
| [kev-4b](https://huggingface.co/jaredpalmer/kev-4b) | 4B | no | Apache-2.0 | 88.4 | 74.7 | — | 109 | 34 |
| [Laya](https://huggingface.co/convaiinnovations/laya) | 0.4B | no | Apache-2.0 | 45.4 | 46.4 | — | 23 | 11 |

- Every model gets the same Jev-shaped questions; select-all questions become one yes/no per option, which costs CvsD1
  1.4–1.8 points against its native evaluation (96.1 and 92.5). **Held-out images**: the 4 image datasets of the CvsD1
  image test that none of these models trained on (772 questions). **Times**: each suite end to end, 4 requests in
  flight; cvs-d1 0.4.2 was measured 2026-10-05 on the same GPU model, and the row for version 0.4.1 is the same weights on
  the engine before it. ² Refuses inputs over 8,192 tokens (2 % and 1 % of the questions), counted wrong.
- No other model trained on these suites, but they come from the same authors and judges as cvs-d1's training data,
  so they favour cvs-d1.
- cvs-d1 is the most accurate open model at 4.5B parameters or less on both suites (paired tests, p ≤ 0.023) and ties
  imajev-4b on held-out images; the 27B openjev is higher on Text Decisions. Among the 4B models only jpt-4b is faster
  on Text Decisions, and kev-4b and jpt-4b on AI Response Review.

Protocol, per-model setups, paired tests and raw reports: [reports/competitors](https://github.com/Jwuthri/SelfJev/blob/master/reports/competitors/README.md).
<!-- cvs-d1:comparison:end -->
