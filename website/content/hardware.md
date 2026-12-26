**Use an NVIDIA GPU for the supported server.** `cvs-d1 serve` selects CUDA by default and does not offer a CPU or MPS device flag. A full-model Apple Silicon experiment is measured below through the lower-level tree engine; it is not a validated Mac serving setup.

## A practical starting point

| Workload | GPU / VRAM | System RAM | CPU | Status |
|---|---|---|---|---|
| Light inference | NVIDIA, 24 GB | 16–32 GB | 4 vCPUs | Measured on an A10G: texts up to 32K tokens with 50 questions fit (21.1 GB peak) |
| 8 GB card (RTX 4060 class) | NVIDIA, 8 GB | 16 GB | 4 vCPUs | 4-bit build measured: texts up to 16K tokens fit (6.0 GiB peak); see below |
| Smaller-memory experiment | NVIDIA, 16 GB | 16–32 GB | 4+ vCPUs | Documented floor; workload-dependent, not a measured minimum |
| Long inputs or more concurrency | NVIDIA, 48 GB | 32 GB+ | 8 vCPUs | Conservative starting point; measure your workload |
| Fine-tuning | L40S, 48 GB | 64 GB used on g6e.2xlarge | 8 vCPUs | Training recipe run on this class of machine |
| CPU-only | None | 32 GB budget for an experiment | Modern multicore CPU | Unsupported CLI path; no measured latency or minimum |
| Marketing and docs site | None | No dedicated runtime required | None at runtime | Static Next.js export |

System RAM and GPU VRAM are separate resources. Extra system RAM does not automatically compensate for too little VRAM in this engine.

## Compare measured GPU response times

The [interactive hardware comparison](/#hardware) shows how long one request takes with **cvs-d1-4B** on A10G, L40S, and H100: texts from 512 to 32,000 tokens, with 1 to 50 questions about the same text. It runs the native tree engine that `cvs-d1 serve` uses, version 0.4.2, measured on October 5, 2026; the fainter bar in the chart is version 0.4.1, measured on September 30. Each value is the median of up to 20 warmed requests (at least 3), with three answer options per question. The times are measured inside the process, without HTTP or network time. The chart links each GPU to its raw benchmark; the [full tables](https://github.com/Jwuthri/SelfJev/blob/master/reports/bench/selfjev4b_qsweep_v042_summary.md) add decisions per second and the cost of each extra question.

## Version 0.4.2 against 0.4.1

Version 0.4.2 (October 5, 2026) changed the engine, not the model: the same weights answer faster. One request with one question, median time:

| Text tokens | A10G 0.4.1 | A10G 0.4.2 | L40S 0.4.1 | L40S 0.4.2 | H100 0.4.1 | H100 0.4.2 |
|---|---:|---:|---:|---:|---:|---:|
| 512 | 241 ms | **158 ms** | 145 ms | **93 ms** | 146 ms | **94 ms** |
| 2,048 | 584 ms | **434 ms** | 243 ms | **146 ms** | 166 ms | **99 ms** |
| 8,192 | 2,558 ms | **1,545 ms** | 1,173 ms | **624 ms** | 506 ms | **244 ms** |
| 16,384 | 7,157 ms | **3,159 ms** | 3,129 ms | **1,334 ms** | 1,290 ms | **494 ms** |
| 32,000 | 22,019 ms | **6,721 ms** | 9,146 ms | **2,739 ms** | 4,033 ms | **1,055 ms** |
| 0.4.2 is faster by | | 1.3–3.3× | | 1.6–3.3× | | 1.5–3.8× |

| Same weights, two engine versions | 0.4.1 | 0.4.2 |
|---|---:|---:|
| Text Decisions, all 1,991 questions, four requests in flight on one L40S | 167 s | **100 s** |
| AI Response Review, all 946 questions, same setup | 68 s | **41 s** |
| Accuracy, Text Decisions | 96.1% | 96.2% |
| Accuracy, AI Response Review | 92.6% | 92.6% |
| Accuracy, image test (2,002 questions) | 90.5% | 90.5% |

- **Long texts gain the most.** A 32,000-token text takes 2.7 s on an L40S instead of 9.1 s, and uses less memory (15.5 GB reserved instead of 20.2 GB).
- **The answers are the same.** Each test set differs by a handful of near-tie questions, none of it significant.
- **Many questions about a short text did not get faster.** With 25 or 50 questions on a text of 2,048 tokens or less, the A10G and the L40S take about as long as before; the answer branches are most of the work there.

## Many questions about one text

The shared-prefix tree reads the text once. Each question then adds only its own short branch. On a **24 GB A10G** with version 0.4.2:

| Text tokens | 1 question | 5 | 10 | 25 | 50 | 50 questions with 0.4.1 | Peak GPU memory, 1 → 50 questions |
|---|---:|---:|---:|---:|---:|---:|---|
| 512 | 158 ms | 265 | 349 | 711 | 1,444 | 1,470 | 8.1 → 10.3 GB |
| 2,048 | 434 ms | 519 | 598 | 1,019 | 1,730 | 1,945 | 8.5 → 10.5 GB |
| 8,192 | 1,545 ms | 1,640 | 1,740 | 2,197 | 3,016 | 4,576 | 9.9 → 11.5 GB |
| 16,384 | 3,159 ms | 3,264 | 3,392 | 3,959 | 5,112 | 9,607 | 11.8 → 12.6 GB |
| 32,000 | 6,721 ms | 6,856 | 7,123 | 7,884 | 9,460 | 27,760 | 15.5–18.0 GB |

- **Memory follows the text, not the questions.** The weights take about 8 GB, and 50 questions add at most 2.5 GB. Every workload above fits on the 24 GB card.
- **Latency grows far more slowly than the number of questions.** Fifty questions take 1.4–9.1× as long as one. One request with 50 questions is 5–36× faster than 50 requests with one question each.
- **Faster GPUs cut the time, not the memory.** Fifty questions about a 2,048-token text take 1,730 ms on the A10G, 804 ms on an L40S and 334 ms on an H100. Memory use is the same on all three.

These requests use synthetic text and are sent one at a time. The 32K rows measure time and memory only: the model was trained on texts up to 16K tokens.

## Apple Silicon experiment

We also ran **cvs-d1-4B** on a local **M5 Pro with a 20-core GPU and 48 GB of unified memory** (September 28, 2026, with the engine before version 0.4.2). The adapter was merged into Qwen3.5-4B in bf16 and scored through `TreeServer` on PyTorch MPS. The test used synthetic repeated text and three answer options per question. These are local call times, including tokenization but excluding HTTP and network time; each cell is the median of 10 calls after two warm-ups.

| Text length | 1 question | 16 questions |
|---|---:|---:|
| 8 tokens | 688 ms | 6,786 ms |
| 512 tokens | 2,018 ms | 8,599 ms |

The MPS path uses PyTorch's slower reference implementation for the model's gated recurrent operation. The [raw samples](https://github.com/Jwuthri/SelfJev/blob/master/reports/latency/mac_m5_pro_selfjev4b.json) and [benchmark script](https://github.com/Jwuthri/SelfJev/blob/master/scripts/bench_local_mps.py) make this small experiment reproducible. The supported CLI still requires CUDA.

## An 8 GB GPU: 4-bit and 8-bit builds

The full model needs about **9 GB for bf16 weights alone**, so it does not load on an 8 GB card such as an RTX 4060. Two pre-quantized builds do: [4-bit (NF4)](https://huggingface.co/Jwuthrich/selfjev-4b-vision-4bit) and [8-bit](https://huggingface.co/Jwuthrich/selfjev-4b-vision-8bit), both made with bitsandbytes from the same merged weights.

```bash
pip install "cvs-d1[serve,gpu,quant]"
cvs-d1 serve --quantized-model Jwuthrich/selfjev-4b-vision-4bit
```

We scored them on all 3,657 [Decision Bench](https://huggingface.co/datasets/Jwuthrich/selfjev-decision-bench) questions on an A10G whose memory we capped at 7.2 GiB, the usable memory of an 8 GB card.

| Build | Decision Bench (3,657) | eval2 (1,991) | eval_llm (946) | compact (720) |
|---|---:|---:|---:|---:|
| bf16 (full model) | 95.9% | 96.1% | 92.5% | 100% |
| 8-bit | 95.3% | 95.2% | 92.0% | 100% |
| 4-bit (NF4) | 95.0% | 94.7% | 92.0% | 100% |

Peak GPU memory and median time for one question with version 0.4.2 (memory in GiB allocated; the weights alone are 8 for bf16 and about 3 for 4-bit):

| Text length | bf16 | 8-bit | 4-bit |
|---|---:|---:|---:|
| 2,048 tokens | 8.3, 434 ms | 4.8, 558 ms | 3.4, 454 ms |
| 8,192 tokens | 9.2, 1,545 ms | 5.8, 1,767 ms | 4.3, 1,565 ms |
| 16,384 tokens | 10.4, 3,159 ms | out of memory at 7.2 GiB | 5.6, 3,193 ms |

- **Use 4-bit on an 8 GB card.** It costs about one point against bf16, reads texts up to 16K tokens, and one 2K-token request takes 454 ms on the A10G (bf16: 434 ms; with version 0.4.1 it took 604 ms). Most of its eval2 loss is in multi-select questions, where the exact set of answers must match.
- **8-bit is slightly more accurate but needs about 10 GB for long texts.** It also runs slower (558 ms for the same request).
- **Measured on text.** Images use the same vision tower as the full model (loaded from the Qwen3.5-4B base on the first image); the quantized path was not scored on images.
- **bitsandbytes needs an NVIDIA GPU with CUDA** (Linux or Windows). The raw reports are in the [repository](https://github.com/Jwuthri/SelfJev/blob/master/reports/quant/summary.md).

A **16 GB RAM CPU machine is not a supported minimum**. No CPU artifact or llama.cpp/GGUF serving path is provided on this page.

## Context length and concurrency matter

CvsD1's context limit is configurable with `--max-length`; the default is **32,768 tokens** for the formatted document plus the longest question/candidate path. Prompt formatting and options also consume this budget.

The underlying [Qwen3.5-4B configuration](https://huggingface.co/Qwen/Qwen3.5-4B/blob/main/config.json) has a native **262,144-token** context window. That is base-model capacity, not a validated cvs-d1 serving limit: training used texts up to 16K, and we have not validated full-window inference or accuracy in this engine. Raising the flag alone does not establish usable capacity.

For comparison, [Jev's published limits](https://docs.typesafe.ai/models) are **32K tokens for state plus the longest question**, and **64K tokens for state plus all questions combined** (checked September 28, 2026). Self-hosting lets you experiment with a larger budget, subject to memory and validation on your documents.

Memory use grows mainly with document length, [as measured above](#many-questions-about-one-text); question and candidate branches add little, and batching adds more. Since version 0.4.2 the text is read without an attention mask; only question and answer tokens carry one, so a request with very many questions and options is what costs extra.

Start with short inputs and conservative batching. The controls are:

```bash
uv run --no-sync cvs-d1 serve \
  --max-length 4096 \
  --max-batch-tokens 4096
```

`--max-length` limits the state plus the longest question/candidate path. `--max-batch-tokens` controls packing; it is not a hard memory cap for a single large request tree. Reduce question and candidate counts as well if you run out of memory. Longer-than-allowed input is rejected, not silently truncated.

## Disk and first startup

Budget **50 GB of free disk** for the checkout, Python/CUDA dependencies, adapter, model cache, and temporary files. This is a planning allowance, not a measured minimum. Building a Docker image with baked-in weights may require additional space.

## What has actually been measured?

The current model's latency and memory are measured on A10G, L40S and H100, and a smaller experiment ran on an M5 Pro. The native tree engine also has an A10G correctness check, and the training recipe ran on an L40S. L4 latency, Mac serving and full-model CPU inference remain unvalidated. See the linked reports for the configuration and scope of each measurement.

Sources: [question sweep](https://github.com/Jwuthri/SelfJev/blob/master/reports/bench/selfjev4b_qsweep_v042_summary.md), [the 0.4.2 engine report](https://github.com/Jwuthri/SelfJev/blob/master/reports/engine_2026-10-05/README.md), [deployment notes](https://github.com/Jwuthri/SelfJev/blob/master/docs/deploy.md), [engine loader](https://github.com/Jwuthri/SelfJev/blob/master/src/selfjev/engine/qwen35.py), [tree packing](https://github.com/Jwuthri/SelfJev/blob/master/src/selfjev/engine/tree.py), [GPU engine check](https://github.com/Jwuthri/SelfJev/tree/master/reports/selfjev_4b_treeserver), and [latency methodology](https://jwuthri.github.io/SelfJev/speed/).
