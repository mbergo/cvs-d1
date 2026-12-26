# Evaluation report

- model `Qwen/Qwen3.5-4B` @ `851bf6e806` (shared-prefix tree, forward only: text once per request, each question once, then each candidate), adapter/checkpoint `weights/cvs_d1_4b_vision`, prompt `challenger-state-first-v1` (6c9d8459ac44)
- data data/ova/hf.jsonl, data/ova/eval.jsonl; splits ['test']; n=3471; calibration `None`
- cuda / bfloat16; 2026-10-05T08:19:56+0000; wall 86.7s

## Overall

question accuracy 84.0%

![reliability](reliability.svg)

**binary**: n 984, positives 475, accuracy 0.918, precision 0.940, recall 0.886, f1 0.912, auroc 0.973, brier 0.066, log_loss 0.225, ece 0.043

**multiclass**: n 2143, accuracy 0.855, macro_f1 0.938, log_loss 0.439, brier 0.216, ece_top_label 0.050

**multilabel**: n 344, labels 2029, exact_match 0.523, micro_f1 0.745, macro_f1 0.841, label_auroc 0.943, brier 0.076, log_loss 0.248, ece 0.025

## By family

| family | n | question acc % | details |
|---|---|---|---|
| eval_adversarial | 27 | 96.3 | bin acc 93.3 F1 90.9 AUROC 0.944 ECE 0.052; mc acc 100.0 mF1 100.0 ECE 0.001; ml EM 100.0 µF1 100.0 ECE 0.033 |
| eval_agent_output | 26 | 88.5 | bin acc 92.9 F1 92.3 AUROC 1.000 ECE 0.082; mc acc 85.7 mF1 86.7 ECE 0.159; ml EM 80.0 µF1 94.1 ECE 0.091 |
| eval_evidence | 17 | 94.1 | bin acc 100.0 F1 100.0 AUROC 1.000 ECE 0.025; ml EM 50.0 µF1 66.7 ECE 0.186 |
| eval_multilabel | 32 | 93.8 | bin acc 100.0 F1 100.0 AUROC 1.000 ECE 0.082; mc acc 100.0 mF1 100.0 ECE 0.011; ml EM 91.7 µF1 97.0 ECE 0.039 |
| eval_policy | 22 | 72.7 | bin acc 76.9 F1 80.0 AUROC 0.905 ECE 0.157; mc acc 60.0 mF1 42.9 ECE 0.393; ml EM 75.0 µF1 94.1 ECE 0.180 |
| eval_routing | 25 | 96.0 | bin acc 100.0 F1 100.0 AUROC 1.000 ECE 0.022; mc acc 100.0 mF1 100.0 ECE 0.080; ml EM 50.0 µF1 80.0 ECE 0.088 |
| eval_urgency_sentiment | 22 | 95.5 | bin acc 90.0 F1 92.3 AUROC 1.000 ECE 0.118; mc acc 100.0 mF1 100.0 ECE 0.056; ml EM 100.0 µF1 100.0 ECE 0.024 |
| heldout_boolq | 300 | 87.7 | bin acc 87.7 F1 89.3 AUROC 0.952 ECE 0.069 |
| heldout_emotion_multiclass | 300 | 57.0 | mc acc 57.0 mF1 45.6 ECE 0.205 |
| heldout_intent_clinc | 300 | 96.7 | mc acc 96.7 mF1 97.0 ECE 0.015 |
| heldout_question_type_trec | 300 | 91.0 | mc acc 91.0 mF1 89.3 ECE 0.042 |
| heldout_sentiment_sst2 | 300 | 92.7 | bin acc 92.7 F1 92.3 AUROC 0.982 ECE 0.075 |
| heldout_topic_dbpedia | 300 | 98.0 | mc acc 98.0 mF1 97.8 ECE 0.011 |
| hf_emotions_multilabel | 300 | 47.3 | ml EM 47.3 µF1 69.3 ECE 0.026 |
| hf_intent_banking77 | 300 | 96.3 | mc acc 96.3 mF1 96.4 ECE 0.016 |
| hf_nli | 300 | 94.7 | bin acc 94.7 F1 92.5 AUROC 0.983 ECE 0.045 |
| hf_sentiment_tweets | 300 | 68.3 | mc acc 68.3 mF1 69.5 ECE 0.112 |
| hf_topic_agnews | 300 | 90.0 | mc acc 90.0 mF1 90.0 ECE 0.057 |

## by hard case

| slice | n | question acc % |
|---|---|---|
| (none) | 3042 | 83.5 |
| contradiction | 107 | 99.1 |
| distractor | 33 | 84.8 |
| double_negation | 6 | 83.3 |
| evidence_end | 13 | 92.3 |
| evidence_middle | 11 | 81.8 |
| evidence_start | 9 | 100.0 |
| exception | 7 | 57.1 |
| hypothetical | 7 | 100.0 |
| injection | 10 | 100.0 |
| lexical_overlap | 20 | 100.0 |
| long_state | 50 | 90.0 |
| missing_evidence | 104 | 94.2 |
| multi_positive | 81 | 48.1 |
| multi_turn | 9 | 88.9 |
| negation | 30 | 96.7 |
| new_label_names | 3 | 100.0 |
| nota | 46 | 100.0 |
| numeric_reasoning | 16 | 87.5 |
| paraphrase | 22 | 90.9 |
| role_reversal | 15 | 93.3 |
| sarcasm | 12 | 100.0 |
| temporal_reasoning | 29 | 75.9 |
| zero_positive | 6 | 100.0 |

## by state tokens

| slice | n | question acc % |
|---|---|---|
| 00000-00127 | 3213 | 83.7 |
| 00128-00511 | 206 | 87.4 |
| 00512-02047 | 52 | 90.4 |

## by candidates

| slice | n | question acc % |
|---|---|---|
| 01 | 984 | 91.8 |
| 03 | 310 | 69.4 |
| 04 | 333 | 89.5 |
| 05 | 22 | 95.5 |
| 06 | 1218 | 73.5 |
| 07 | 49 | 100.0 |
| 08 | 555 | 96.2 |

## Paraphrase groups

11 groups; same prediction 63.6%; all correct 81.8%

## Multiclass abstention (coverage vs error on accepted)

| abstain_below | coverage % | error % |
|---|---|---|
| 0.0 | 100.0 | 14.5 |
| 0.4 | 98.8 | 13.9 |
| 0.5 | 96.8 | 12.9 |
| 0.6 | 91.9 | 10.9 |
| 0.7 | 86.7 | 8.8 |
| 0.8 | 81.2 | 7.2 |
| 0.9 | 72.6 | 4.5 |

## Reliability: binary

| bin | n | mean confidence | observed frequency |
|---|---|---|---|
| [0.0,0.1) | 414 | 0.038 | 0.034 |
| [0.1,0.2) | 64 | 0.139 | 0.266 |
| [0.2,0.3) | 20 | 0.250 | 0.400 |
| [0.3,0.4) | 23 | 0.349 | 0.478 |
| [0.4,0.5) | 15 | 0.450 | 0.267 |
| [0.5,0.6) | 27 | 0.552 | 0.704 |
| [0.6,0.7) | 26 | 0.657 | 0.846 |
| [0.7,0.8) | 47 | 0.757 | 0.851 |
| [0.8,0.9) | 68 | 0.861 | 0.897 |
| [0.9,1.0] | 280 | 0.966 | 0.996 |

## Reliability: multiclass

| bin | n | mean confidence | observed frequency |
|---|---|---|---|
| [0.1,0.2) | 1 | 0.192 | 1.000 |
| [0.2,0.3) | 7 | 0.249 | 0.429 |
| [0.3,0.4) | 18 | 0.368 | 0.278 |
| [0.4,0.5) | 42 | 0.461 | 0.357 |
| [0.5,0.6) | 106 | 0.552 | 0.509 |
| [0.6,0.7) | 111 | 0.645 | 0.532 |
| [0.7,0.8) | 117 | 0.754 | 0.684 |
| [0.8,0.9) | 186 | 0.852 | 0.699 |
| [0.9,1.0] | 1555 | 0.984 | 0.955 |

## Reliability: multilabel

| bin | n | mean confidence | observed frequency |
|---|---|---|---|
| [0.0,0.1) | 1183 | 0.034 | 0.021 |
| [0.1,0.2) | 204 | 0.143 | 0.118 |
| [0.2,0.3) | 87 | 0.250 | 0.207 |
| [0.3,0.4) | 65 | 0.350 | 0.323 |
| [0.4,0.5) | 57 | 0.451 | 0.474 |
| [0.5,0.6) | 52 | 0.549 | 0.519 |
| [0.6,0.7) | 80 | 0.652 | 0.525 |
| [0.7,0.8) | 68 | 0.746 | 0.632 |
| [0.8,0.9) | 70 | 0.852 | 0.786 |
| [0.9,1.0] | 163 | 0.963 | 0.969 |
