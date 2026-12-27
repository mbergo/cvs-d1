# A base that is not Qwen: what was measured on 2026-12-26

**Question:** which model can replace the Qwen3.5 base and still answer Jev-style decisions well?

**Answer:** Gemma 4 E4B. With no adapter and no training it answers 86.9% of the 398 questions of `data/eval.jsonl`
through this repository's own server code. The released Qwen adapter answers 92.0% of the same questions. The gap to
close with a fine-tune is 5 points.

## Numbers

All rows are the 398 questions of `data/eval.jsonl` unless the row says otherwise. Scored by `score.py` from the rows in
`raw/`.

| Model | Qwen inside? | All | Yes/no (204) | One of N (105) | Several of N (89) | Source |
|---|---|---|---|---|---|---|
| Qwen3.5-4B + released adapter (reference) | yes | 92.0% | 94.1% | 92.4% | 86.5% | `raw/qwen35_4b_adapter_raw.json` |
| **Gemma 4 E4B, no adapter, options listed in the question** | **no** | **86.9%** | 92.2% | 84.8% | 77.5% | `raw/gemma4_e4b_engine_optlists.json` |
| Gemma 4 E4B, no adapter, question as written | no | 82.7% | 92.2% | 78.1% | 66.3% | `raw/gemma4_e4b_engine_plain.json` |
| Gemma 4 E4B, no adapter, plain transformers readout (cross-check) | no | 83.4% | 92.2% | 80.0% | 67.4% | `raw/gemma4_e4b_raw.json` |
| Von (ModernBERT-large, archived by its author) | no | 47.7% of the first 111 | 61.9% | 40.7% | 14.3% | `raw/von_partial_111.json` |
| Laya (ModernBERT-large) | no | 45.4% on eval2, an earlier run | | | | `reports/competitors/eval2/` |
| FLock this-that-model 1.2 | **yes** (`Qwen3_5ForCausalLM` in its `config.json`) | not finished | | | | `raw/runners_status.json` |
| Google Decision Maker (MediaPipe, Gemma 4 E4B LiteRT) | no | see "Google Decision Maker" below | | | | `raw/runners_status.json` |

"Options listed in the question" is the transform `cvs_d1.core.options.with_option_lists`. `cvs-d1 serve` applies it to
every request, so 86.9% is the number the server gives. `data/ova/eval.jsonl` is the same 398 questions with the
transform already applied, for `cvs-d1 eval`.

## What the numbers say

- **Gemma 4 E4B is the base to use.** It is the only candidate without Qwen that is near the reference.
- **Yes/no questions are already at 92.2%**, 2 points under the trained Qwen adapter. The loss is in questions with
  options: 84.8% against 92.4% for one of N, 77.5% against 86.5% for several of N.
- **A decision threshold does not close the gap.** Retuning the yes/no cut on these rows moved the result by less than
  a point. The remaining gap needs training.
- **FLock is a Qwen3.5 model.** It does not answer the question.
- **Von and Laya are far behind** without training on this kind of question.

## Speed

Gemma 4 E4B on the ZeroGPU GPU of a Hugging Face Space, bfloat16, one request per question:

- Median model time: 72 ms for a median of 346 input tokens.
- 398 questions: 52.7 s of GPU time, 0.13 s per question including the Python around the model.
- The Qwen adapter on the same Space, without its fast kernels: median 102 ms.

The Gemma engine runs one sequence per candidate answer, so a question with N options reads the text N times. The Qwen
engine reads it once. For one or a few questions per text the two are close; for many questions on one long text the
Gemma engine is slower until it gets a shared-prefix path.

## Self fine-tuning: keep the command, keep it off the server

- `cvs-d1 finetune --base gemma-4-e4b` stays. It is how the 5-point gap is closed: `scripts/train/gemma_e4b.sh`.
- The HTTP fine-tuning jobs (`/v1/fine_tuning/jobs`) stay off in the Gemma container. They only start when the server
  is given a fine-tuning home, and `deploy/entrypoint-gemma.sh` does not give one. A decision service that can retrain
  itself from requests is one more thing to audit, and the offline command does the same work.

## How to run it

1. Train the adapter on a GPU box: `bash scripts/train/gemma_e4b.sh RUN TRAIN.jsonl.gz`. Its first step repeats the
   86.9% above and stops if the result is under 84.9%.
2. Build the server image: `deploy/Dockerfile.gemma` (the header has the commands).
3. Run it with the adapter mounted at `/adapter` and `CVS_D1_API_KEYS` set.

## Limits of these numbers

- 398 questions: one question is 0.25 points, and a 2-point difference is inside the noise.
- The questions were written by a model and reviewed by a model (see `data/eval.jsonl`, `provenance`).
- The Qwen reference here is 92.0%; the 96.1% in the public tables is on eval2 (1,991 questions), a different set.
  Gemma was not run on eval2.
- No Gemma adapter has been trained. The size of the gain from training is not known.
- The `device: cpu` in the notes of the engine rows is the load device; the model was moved to the GPU before scoring.
