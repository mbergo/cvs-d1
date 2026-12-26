# End-to-end test, 2026-10-05 11:40 PDT

**21 of 21 checks passed.**

- commit: e485511940583249bab3ea51008d97ef9825f4aa
- fine-tuning: True
- deployment: `cvs-d1 deploy aws up --name e2e-1005-1116 --instance g6e.xlarge --region us-east-2 --ref e485511940 --fine-tuning`
- instance: i-076cbd4da9fc4de4c
- ready after: 5.5 min (launch, install, model download)
- teardown: terminated; security group and key pair deleted
- cost: ≈ $0.74 (g6e.xlarge, 0.40 h)

| check | result | time | detail |
|---|---|---|---|
| deploy: the server answers /health | pass | 0.0 s | http://3.141.35.148:8000 |
| health (open) | pass | 0.1 s | {'status': 'ok', 'model': 'cvs-d1-4b', 'queue': 0} |
| auth: a wrong key is refused | pass | 0.1 s | 401 authentication_error |
| models | pass | 0.1 s | ['cvs-d1-4b'] |
| decisions: every question type answered right | pass | 0.2 s | {'refund': 0.993, 'spam': 0.011, 'paid': 1.0, 'team': 'billing', 'urgency': 1.99, 'topics': ['invoice']} |
| Jev compatibility: /api/alpha/decisions with model jev-latest | pass | 0.5 s | {'refund': 0.993, 'spam': 0.011, 'paid': 1.0, 'team': 'billing', 'urgency': 1.99, 'topics': ['invoice']} |
| object state (JSON) | pass | 0.2 s | {'refund': 0.993, 'spam': 0.011, 'paid': 1.0, 'team': 'billing', 'urgency': 1.989, 'topics': ['invoice']} |
| errors: 422 with the field, 404 for an unknown model | pass | 0.2 s | 422 questions.q.criteria; 404 model |
| 16 concurrent requests | pass | 1.2 s | 16 requests in 1.2 s; per request p50 1124 ms, max 1155 ms |
| bursts of mixed traffic: none stalls (slowest < 3x median time per token) | pass | 26.4 s | 12 of 20 bursts over 4K tokens: median 137 ms per 1K tokens, slowest 146 |
| images: photos sent as files, answered right | pass | 5.9 s | 45 of 48 questions right on 24 photos; per request p50 217 ms |
| images: text and image parts in one state | pass | 1.2 s | {'q0': 'bean rust', 'q1': 0.963} |
| images: an unreadable image is a 422 | pass | 0.2 s | 422 invalid_request_error: state: an image part must be a base64 image data URL (UnidentifiedImageError: cannot identify image file <_io.BytesIO ob |
| images: 8 concurrent requests | pass | 0.8 s | 8 photos at once in 0.8 s; 15 of 16 right |
| images: the async client | pass | 0.7 s | 7 of 8 right |
| fine-tuning: upload the training and validation files | pass | 1.1 s | {'train': 'file_b85594260fcb47bb97158123: 207 rows, 508 questions', 'val': 'file_743b9c294eaa464890f9239f: 17 rows, 41 questions'} |
| fine-tuning: a bad line is named | pass | 0.1 s | 422 file.line_2: line 2: Value error, answers must cover exactly the questions: ['q0', 'q1'] |
| fine-tuning: a supervised job succeeds and its model answers | pass | 262.3 s | cvs-d1-4b:ft-e2e-supervised-d883b02b in 4.4 min; events ['succeeded: cvs-d1-4b:ft-e2e-supervised-d883b02b', 'validation at step 0', 'validation at step 15']; answers {'refund': 0.999, 'spam': 0.001, 'paid': 1.0, 'team': 'billing', 'urgency': 1.999, 'topics': ['invoice']} |
| fine-tuning: a rlcd job succeeds and its model answers | pass | 242.1 s | cvs-d1-4b:ft-e2e-rlcd-d4efd0fb in 4.0 min; events ['succeeded: cvs-d1-4b:ft-e2e-rlcd-d4efd0fb', 'validation at step 0', 'validation at step 15']; answers {'refund': 0.999, 'spam': 0.002, 'paid': 1.0, 'team': 'billing', 'urgency': 1.999, 'topics': ['invoice']} |
| fine-tuning: a folder of photos + text rows -> a model that reads images | pass | 192.2 s | 200 rows (150 photos + 50 texts, 421 questions, 19.9 MB) -> cvs-d1-4b:ft-e2e-images-29e45655 in 3.2 min; beans held-out photos right: 30/32 before, 30/32 after |
| metrics | pass | 0.1 s | ['cvs_d1_requests_total{route="/api/alpha/decisions",status="200"} 1', 'cvs_d1_requests_total{route="/health",status="200"} 3', 'cvs_d1_requests_total{route="/v1/files",status="200"} 3', 'cvs_d1_requests_total{route="/v1/files",status="422"} 1', 'cvs_d1_requests_total{route="/v1/fine_tuning/jobs",status="200"} 3', 'cvs_d1_requests_total{route="/v1/fine_tuning/jobs/ftjob_29e45655d4ca4419ba24" |

Every HTTP call, with its request, response and time: [transcript.jsonl](transcript.jsonl).
