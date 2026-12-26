# jpt-4b and decider-4b: why they are fast, where they are accurate, what we can take

2026-10-04. Sources: both model cards, the serving code of each (llm2jev 0.6.1, MIT; decider-ai 1.4.0, Apache-2.0: `SERVING.md`,
`engine_v2.py`, `shared_prefix.py`, `prompt.py`, `data/`), our own runs of both on one L40S (`reports/competitors/`), and our
latency sweep (`reports/bench/cvs_d1_4b_qsweep_summary.md`). No GPU was used for this note. Numbers about our own time split come
from `scripts/eval/competitors/workload.py` and are a model fitted on the sweep, not a profile.

> **Update 2026-10-05.** S1 and S2 below are done: eval2 end to end 167 → 100 s on the same L40S, a 32K-token request
> 9.1 → 2.7 s, same answers ([report](../engine_2026-10-05/README.md)). The profile corrected the time split modeled in
> section 1: on the released engine the Gated DeltaNet path was 58 % of the time and the MLPs 15 %; the fixed cost was
> mostly per-level work there, not request overhead.

## Short version

- **Accuracy on our own tests: we are ahead of both**, on every question type and almost every trap (eval2 94.7 vs jpt 92.5 and
  decider 90.8; eval_llm 90.7 vs 85.0 and 82.8; same requests). jpt-4b is ahead only on the public JevBench hard items
  (78.4 vs 66.7) and on typed-decisions, which it trains on. decider-4b ties us on JevBench (83.1 vs 83.5) and is behind elsewhere.
- **Speed is not about how much they compute.** On eval2 we compute 1.13 M tokens and jpt-4b 1.00 M. They are faster because
  (1) their engines cost almost nothing per request, where ours costs ≈ 74 ms, (2) their text runs through plain causal
  attention, where ours pays for a dense mask, and (3) they read one answer token per question, where we add a branch per option
  (14 % of our tokens on eval2, nearly all of them when a question has 60+ options).
- **What to take:** two engine changes that need no retraining (attention over the text without the dense mask; less fixed cost
  per request), decider's way of adding new data without moving old answers (replay rows trained toward the previous model's own
  probabilities), and generated data whose labels are computed by code.

## 1. Speed

### What each one does

| | cvs-d1-4b (TreeServer) | jpt-4b (llm2jev + vLLM) | decider-4b (`decider.serve`) |
|---|---|---|---|
| readout | one branch per option, yes/no at its end | one token after `Answer:`, softmax over option letters | one token at `Answer: (`, softmax over option letters |
| cost of k options | k branches (≈ 19 tokens each) | nothing extra | nothing extra |
| the text | once per request, exact (tree) | once, from vLLM's prefix cache (Qwen3.5: only at 528-token block boundaries) | once when ≥ 768 tokens and > 1 question (cache fork); else repeated per question |
| attention over the text | dense T × T mask built on the CPU | plain causal (fast kernels) | plain causal |
| per forward | eager PyTorch, 3 DeltaNet passes per layer (text, questions, leaves) | vLLM, continuous batching | CUDA graphs captured at start-up for 89 (batch, length) shapes, replayed |
| eval2, 4 requests in flight, one L40S | 166 s | 90 s | 145 s |

Other details worth knowing:

- llm2jev sends all questions of a request to the engine in one call and lets the engine schedule them; it measured one request
  per question as slower (its `docs/architecture.md`).
- decider tokenizes on a CPU pool, keeps one GPU thread, and merges rows from different requests into one forward with a small
  cost model (`batching.py`: a forward costs 512 tokens of overhead plus batch × padded length).
- decider found that cached two-pass forwards give wrong answers with the cuDNN attention backend and turns it off. We already
  do (`engine/tree.py`).
- decider's graphs reserve ≈ 25 GB on the 4B. That does not fit our 8 GB quantized target.

### Where our 166 s goes

`uv run python scripts/eval/competitors/workload.py --llm2jev <checkout>`:

| eval2 through Jev's request shape (647 requests, 3,491 questions) | tokens |
|---|---|
| ours: text 715,499 + questions 258,829 + 8,152 leaves 153,701 | 1,128,029 |
| jpt-4b: prefix 716,793 + question suffixes 285,821 | 1,002,614 |

Our sweep (one request at a time, L40S) fits `74 ms + 58 µs per token + attention terms + 1.7 ms per question` (28 cells, median
error 5 %, max 19 %). Applied to the eval2 requests:

| term | eval2 | share |
|---|---|---|
| fixed per request (74 ms) | 48 s | 31 % |
| per token (58 µs, ≈ 17 K tokens/s) | 65 s | 42 % |
| attention over the text (text tokens squared) | 23 s | 15 % |
| branches attending to the text | 12 s | 8 % |
| per question | 6 s | 4 % |
| modeled, one request at a time | 154 s | measured: 166 s with 4 in flight |

What this says:

- The model predicts the measured time as if requests ran one after the other: having 4 in flight buys us almost nothing.
- **The fixed cost is not GPU compute.** One question on a 512-token text takes 145 ms on the L40S and 146 ms on the H100. decider's
  card reports 5 ms for a 228-token request with 3 questions through graphs and `torch.compile`, and 32 ms eager for a 156-token
  one (on its own, faster GPU).
- **Long texts are dominated by the mask.** With one question, the term that grows with the square of the text is 36 % of a
  request at 8 K tokens, 54 % at 16 K and 70 % at 32 K.
- The linear part is close to what the GPU can do, so it only shrinks by computing fewer tokens. The leaves are 13.6 % of them.
- With many options the leaves are everything: on DecisionBench (60 to 113 options per question) we did ≈ 21 rows per minute.

### What to take for speed

| # | change | from | retrain? | expected |
|---|---|---|---|---|
| S1 | Attention over the text as plain causal attention (fast kernel, no mask tensor); a small mask only for branch tokens (`tree_mask(branches_only=True)` already builds it) | both | no | ≈ −25 s on eval2; about 2× on 16 K to 32 K texts |
| S2 | Cut the fixed cost per forward: profile first (≈ $1), then fewer DeltaNet passes for short requests, less CPU work in `pack`, and real sharing between requests in flight; CUDA graphs only if the profile says launches dominate | decider | no | up to −35 s on eval2 |
| S3 | A one-token readout for choice questions: letter the options and read the letters at `Proposed answer:`, a position we already compute. Use it alone for many options, or to shortlist before the leaves | jpt, decider, kev | yes | −14 % tokens on eval2; ≥ 10× with 60+ options; also runs on stock vLLM / SGLang |

S1 + S2 would bring eval2 to roughly 105 to 125 s (modeled, not measured; parity with jpt's 90 s is the best case). S3 is a bet on accuracy: our
two earlier one-branch designs (option pointers, chain layout) lost a little, and jpt and decider score below us on our tests with
exactly this readout. A paired pilot costs ≈ $10.

Not worth taking: serving the tree on vLLM (one prompt per option, and Qwen3.5's state is cached only every 528 tokens: measured
slower for more than 2 questions).

## 2. Accuracy

### Where they beat us, and where they do not

Our tests, same Jev-shaped requests (`reports/competitors/{eval2,eval_llm}`):

| slice | n | ours | jpt-4b | decider-4b |
|---|---|---|---|---|
| eval2, all | 1,991 | 94.7 | 92.5 | 90.8 |
| eval2 yes/no | 1,016 | 96.6 | 94.9 | 92.3 |
| eval2 choice | 593 | 97.1 | 96.1 | 96.1 |
| eval2 select-all | 382 | 86.1 | 80.6 | 78.3 |
| eval2 texts under 512 tokens | 1,135 | 93.7 | 90.0 | 88.5 |
| eval2 "none of the above" is right (`nota`) | 118 | 90.7 | **94.9** | 91.5 |
| eval_llm, all | 946 | 90.7 | 85.0 | 82.8 |

`nota` is the one slice of size where jpt is ahead (7 questions only it gets right, 2 only we do; not significant). Its options
compete in one softmax; ours are scored one by one. We already know we over-pick when nothing fits (CLINC).

JevBench public hard tier (111 items, ± 9 points; families of 6 to 19 items):

| family | n | ours | ours + verdict / JSON batch | jpt-4b | decider-4b |
|---|---|---|---|---|---|
| long_policy | 19 | 53 | 58 | 74 | 53 |
| judge_hard | 17 | 59 | 65 | 76 | 53 |
| temporal_numeric | 15 | 33 | 40 | 40 | 33 |
| probability | 10 | 70 | 70 | 90 | 80 |
| tradeoff | 6 | 50 | 83 | 83 | 33 |
| ambiguous | 7 | 71 | 86 | 86 | 71 |
| multi_hop, trap, adversarial, routing_hard | 37 | 92 | 92 | 92 | 92 |
| all hard | 111 | 66.7 | 72.1 | 78.4 | 65.8 |

### How they train

**jpt-4b** (card): LoRA r = 16 on attention, DeltaNet and MLP projections, merged. Multi-class Brier loss on the option letters.
49,221 questions, one epoch over two option-shuffled copies. One temperature (1.036). The data that matches its JevBench lead:
1,289 long policy / contract / regulation documents written by GPT-6 Luna (4,471 questions), long legal sets (ContractNLI, MAUD,
LegalBench, ConditionalQA, ShARC), table and numeric sets (TAT-QA, MultiHiertt), and rule-arithmetic items generated by a program
(dates, time zones, day counts, caps; the label is computed). Not trained on Jev. Weights are CC BY-NC because of some datasets.

**decider-4b** (card): stage 1 is a full fine-tune on 1.9 M items (≈ 120 public sets and ten generated families with computed
labels). Stage 2 is a LoRA r = 64 on 29,325 harder rows. What is specific to it:

- **Replay toward its own answers.** v2 trained its replay rows on hard labels; that sharpened every answer, the fitted temperature
  rose to 1.94, and its regression set lost a point (0.824 vs 0.834). v2.1 trains the replay rows toward the previous model's own
  probabilities (KL), hard labels only on the new rows: temperature 1.10, regression set 0.831, and the gain on its held-out hard
  set kept (0.556 vs 0.560; 0.469 before).
- **Twins with computed labels** (`decider/data/rules.py`): a record and a rule; a twin with one field changed to flip the answer; a
  twin with the rule inverted. Wrong options named after values in the record. Twelve question forms, ten domains.
- **Contrastive pairs written by a teacher** (`teacher_contrastive.py`): two states that differ in at most eight words, different
  answers; kept only if blind re-answers match, and if blanking the changed sentence lowers confidence in the old answer.
- **Abstention rows** (`augment.py`): 10 % of rows get a "none of these" option; in a quarter of those the real options are
  replaced so abstaining is right.
- **Selection on held-out generated families**, never on JevBench; release rules written before training.
- One temperature per answer type (choice 1.11, yes/no 1.56, score 1.29).

### What to take for accuracy

| # | change | from | why it fits us | cost |
|---|---|---|---|---|
| A1 | Replay rows trained toward the release's own probabilities; labels only on new rows | decider v2.1 | Our last two retrains gained on the target benchmarks and lost 0.3 to 1.0 on our own tests: the problem v2.1 fixed. The trainer already takes soft targets; it needs a weight per row | ≈ $5: the verdict / JSON run again with this one change |
| A2 | Generated twins with computed labels: records and rules, dates, day counts, thresholds, probability | decider, jpt | Our weakest traps are numeric (87.9) and temporal (85.2); JevBench temporal_numeric 33 %; typed-decisions invoices. Labels are exact and free | $0 data (decider's generator is Apache-2.0, or ours), then a retrain |
| A3 | Long policy and contract documents with several conditions | jpt | long_policy 53 vs 74 | ≈ $10 for a Luna batch through our judge, or ContractNLI (CC BY 4.0) with its human labels |
| A4 | "None fits" rows, including option lists where nothing fits | decider | `nota` and the CLINC over-pick | $0, built from existing rows |
| A5 | Minimal-edit pairs with a removal check | decider (Bespoke's recipe) | evidence checking; our brief asks for pairs but does not verify the edit decides | part of the next writer batch |
| A6 | A held-out set of generated families for choosing checkpoints | decider | lets us aim at JevBench-style items without reading JevBench | $0 with A2 |

Already ours or already tried: every option listed in the question; soft targets; Brier-type objectives (`cvs-d1 rlcd`); LoRA on the
MLP (+0.7, not significant, on Qwen3); the cuDNN attention switch; batch-size buckets for the DeltaNet kernels.

Not to take: jpt-4b's weights or outputs (non-commercial), its non-commercial datasets, decider's 742 M-token full fine-tune.

## 3. Order I would do it in

1. **S1 + S2 profile and fix** (≈ $3 of L40S time): no retraining, the release gets faster for everyone, and the speed column on the
   comparison page moves.
2. **A1** (≈ $5): one run that tells whether new data can be added without the dip. If it holds, A2 to A4 go into the same recipe.
3. **S3** only if many-option speed matters to you (≈ $10 pilot).
