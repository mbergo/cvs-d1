# Deploy

`cvs-d1 serve` runs [the API](api.md) on one NVIDIA GPU with at least 16 GB (cvs-d1-4b is Qwen3.5-4B in bf16 plus a
LoRA). Three ways to run it, from the most hands-on to the least.

## On a GPU machine you have

```bash
git clone https://github.com/Jwuthri/SelfJev.git && cd CvsD1
git lfs pull --include "weights/cvs_d1_4b/*"
uv sync --extra serve --extra gpu
CVS_D1_API_KEYS=my-key uv run cvs-d1 serve --host 0.0.0.0 --port 8000
```

The base model (about 9 GB) downloads from Hugging Face on first start, at a pinned revision. Without
`CVS_D1_API_KEYS` (comma-separated) the server accepts every request, which suits a laptop or a private network.
The `my-key` shown above is a placeholder: choose a long random secret and pass the same value as `api_key` in the SDK
or `CVS_D1_API_KEY` in your client environment. Hugging Face tokens and Jev API keys are unrelated to this secret.

Useful flags: `--max-length` (state plus longest question, default 32,768 tokens), `--max-batch-tokens` (tokens packed
per forward pass), `--calibration` (temperatures from `cvs-d1 calibrate`), `--engine vllm --model-dir <merged>` (vLLM on
weights merged by `cvs-d1 merge`: fast for one question per request, slower for many; the default tree engine reads
the text once for all questions, see [speed](speed.md)).
`--engine ollama --ollama-model <name>` serves a GGUF through Ollama on a laptop or CPU box, with no torch ([Ollama](ollama.md)).

## Download the merged model

[cvs-d1-4B merged](https://huggingface.co/Jwuthrich/selfjev-4b-merged) includes the complete base model, merged
fine-tuning weights, tokenizer and configuration (about 9.32 GB of weights). Follow its model card to download
and serve it using `cvs-d1 serve --engine vllm --model-dir <download-directory>` in a compatible vLLM environment.
No separate base or adapter download is needed. The default TreeServer uses the adapter installation above.

## Docker

```bash
git lfs pull --include "weights/cvs_d1_4b/*"
docker build -f deploy/Dockerfile -t cvs-d1 .
docker run --gpus all -p 8000:8000 -e CVS_D1_API_KEYS=my-key cvs-d1
```

The image bakes the base model in (`--build-arg BAKE_MODEL=0` to download it at start instead) and has a health check
on `/health`. `docker compose -f deploy/docker-compose.yml up -d` does the same with `CVS_D1_API_KEYS` from the
environment or an `.env` file.

## AWS, one command

Needs AWS credentials that boto3 finds (for an SSO profile: `AWS_PROFILE=<profile>`) and `pip install "cvs-d1[deploy]"`
(or `uv sync --extra deploy`).

```bash
cvs-d1 deploy aws machines                                   # presets and prices
cvs-d1 deploy aws up --name prod --instance g6.xlarge        # prints the endpoint and a new API key
cvs-d1 deploy aws status --name prod                         # health, uptime, cost so far
cvs-d1 deploy aws list
cvs-d1 deploy aws down --name prod                           # terminates the box, deletes its security group
```

`up` starts NVIDIA's Deep Learning Base AMI and, on first boot, installs this repository at `--ref` (default `master`)
with only the cvs-d1-4b weights, pre-downloads the base model and runs `cvs-d1 serve` as a systemd service on port
8000 behind the key. Setup installs packages and fetches about 9 GB of model: 5.4 min from launch to a healthy server
on a g6e.xlarge in the end-to-end test below; `up` waits for `/health` (up to 30 minutes) unless `--no-wait`. The server
compiles its GPU kernels before `/health` answers (the first request otherwise took 39 s). The deployment
record, key included, is kept in `~/.cvs-d1/deployments/<name>.json`; every resource is tagged `Project=cvs-d1`.

| preset | GPU | $/h (us-east-2, on demand) | for |
|---|---|---|---|
| `g6.xlarge` (default) | L4, 24 GB | 0.805 | the cheapest 24 GB GPU; serving on it is not measured yet |
| `g5.xlarge` | A10G, 24 GB | 1.006 | when L4 capacity is short |
| `g6e.xlarge` | L40S, 48 GB | 1.861 | long texts, more traffic, fine-tuning on the box |
| `g6e.2xlarge` | L40S, 48 GB | 2.242 | as g6e.xlarge with more CPU |
| `p5.4xlarge` | H100, 80 GB | 6.88 | lowest latency; often out of capacity |

Other options: `--region` (default `us-east-2`), `--allow-cidr` (who may reach the port, default everyone; the key still
applies), `--api-key` (bring your own), `--max-hours` (the box terminates itself after that long: a cost cap for
trials), `--ssh` (a key pair and port 22 from your IP, to read `/var/log/cvs-d1-setup.log`).

There is no pause: `down` terminates the box and billing stops; `up` builds a fresh one.

## GCP, one command

Needs the `gcloud` CLI logged in to a project with GPU quota; no cloud library is installed. Step by step, with what
to do when something fails: [GCP runbook](gcp_runbook.md).

```bash
cvs-d1 deploy gcp machines                                                    # one GPU per machine type
cvs-d1 deploy gcp up --name prod --base gemma-4-e4b --accelerator a100 --dry-run   # print the gcloud commands, create nothing
cvs-d1 deploy gcp up --name prod --base gemma-4-e4b --accelerator a100       # one VM: prints the endpoint and a new API key
cvs-d1 deploy gcp status --name prod
cvs-d1 deploy gcp down --name prod
cvs-d1 deploy gcp group up --name fleet --regions us-central1,us-east1 --min 2 --max 100   # a fleet behind one address
cvs-d1 deploy gcp group status --name fleet
cvs-d1 deploy gcp group down --name fleet
```

`up` starts Google's Deep Learning VM image, uploads this repository's source at `--ref` (default `HEAD`; it must be
committed) to a bucket of the project, installs it on first boot, pre-downloads the base and runs `cvs-d1 serve` as a
systemd service on port 8000 behind the key. `--base` is `gemma-4-e4b` (default), `gemma-4-12b`, `gemma-4-26b-a4b`
or a Hugging Face id; the command refuses a base that does not fit the machine's GPU memory. `--adapter gs://...`
serves a LoRA on top of the base; `--fine-tuning` adds the fine-tuning routes (one VM only).

| machine type | GPU | $/h (us-central1, on demand, read 2026-12-28) | for |
|---|---|---|---|
| `g2-standard-8` | L4, 24 GB | see Google's pricing page | the cheapest GPU, and the easiest quota to get in bulk |
| `a2-highgpu-1g` | A100, 40 GB | 3.673 | mid-size bases, longer texts |
| `a2-ultragpu-1g` (default) | A100, 80 GB | 5.069 | every base fits, long texts, fine-tuning next to serving |
| `a3-highgpu-1g` | H100, 80 GB | see Google's pricing page | fastest; sold as Spot only with one GPU: add `--spot` |

`group up` creates one autoscaling managed instance group per region, all behind one global HTTP load balancer.
Each group holds `--min` to `--max` VMs, one GPU each, and grows when its VMs pass `--target` (default 0.7) of
`--rps-per-instance`, the request rate one VM is trusted with: measure it on a single VM first. Capacity grows by
adding VMs and regions, never GPUs per VM. The VMs accept traffic only from the load balancer.

To send a large JSONL workload to a VM or a fleet: [`tools/cvs-d1-batch`](../tools/cvs-d1-batch/README.md), one Go
binary that streams the files, retries, follows the fleet's capacity and resumes after a stop.

What was run for real (2026-12-28, a project without GPU quota): every command of `up`, `group up` and `group down`
was accepted by Google; a two-region fleet was created and removed; a launch refused for quota left nothing behind.
No VM with a GPU has started yet, so the boot script and a request served through the balancer are not proven.

## Fine-tuning on the server

`cvs-d1 serve --fine-tuning` (or `cvs-d1 deploy aws up --fine-tuning`) adds the
[fine-tuning routes](api.md#fine-tuning): upload a JSONL of requests with their expected answers, start a supervised or
RLCD job, and the fine-tuned model is served next to `cvs-d1-4b` as soon as the job succeeds. Jobs train on the same
GPU as serving, one at a time. Our training runs used 48 GB L40S cards (`g6e.2xlarge`; `g6e.xlarge` has the same GPU); a
24 GB card next to serving is untested and likely too small. Job state
lives in `--home` (`CVS_D1_HOME`, default `~/.cvs-d1/server`). In Docker, mount a volume there and add the flag:
`docker run --gpus all -p 8000:8000 -v cvs-d1:/root/.cvs-d1 cvs-d1 uv run --no-sync cvs-d1 serve --host 0.0.0.0 --fine-tuning`.

To train elsewhere (a bigger box, a notebook), run `cvs-d1 finetune` or `cvs-d1 rlcd` there
([fine-tune and RLCD](finetune.md)) and serve the resulting adapter with `cvs-d1 serve --adapter <run>/adapter`.

## Tested end to end

`scripts/aws/e2e.py` deploys a commit this way (`--fine-tuning`), then checks through the SDK: health, auth and error
codes, every question type on a ticket with obvious answers, Jev's paths and model names, 16 concurrent requests, a
supervised and an RLCD fine-tuning job over HTTP and their models; it records every HTTP call and tears the box down.
Last run: [2026-09-28](../reports/e2e/2026-09-28/report.md), 14 of 14 checks passed on an L40S in 26 minutes (≈ $0.81).
A 75-second [video](../reports/e2e/2026-09-28/cvs_d1_e2e.mp4) replays that run from its record
(`scripts/docs/e2e_video.py`: every answer and number on screen comes from the transcript).

## Operating it

- `GET /health`: 200 with the queue depth once the model is loaded (open, for load balancers).
- `GET /metrics`: Prometheus text: requests by route and status, latency, questions and tokens, queue depth (open).
- Every response carries `x-request-id`; errors are JSON (`{"error": {"type", "message", "param"}}`). An unhandled
  error is a 500 whose message names the request id; the server logs its traceback under that id.
- Concurrent requests are batched into shared forward passes (up to 32 requests, 5 ms wait). When 256 requests are
  waiting the server answers 529 with `Retry-After`; the SDK retries 429, 529 and 5xx with backoff.
