# GCP runbook: one VM, a fleet, a batch of millions

The order to follow on a Google Cloud project that has GPU quota. Each step says what to run, what to expect, and
what was and was not proven before the first real run.

**Proven so far (2026-12-28, on a project without GPU quota):** every `gcloud` command of `up`, `group up` and
`group down` was accepted by Google, a two-region fleet was created and removed, and a failed launch left nothing
behind. **Not proven:** no VM with a GPU ever started there. The boot script, a healthy backend and a request served
through the balancer show for the first time in step 2 below. Treat the first VM as the test.

## 0. Before anything

```bash
gcloud auth login && gcloud config set project YOUR_PROJECT
gcloud compute project-info describe --flatten=quotas --format="table(quotas.metric,quotas.limit,quotas.usage)" | grep GPUS_ALL_REGIONS
gcloud compute regions describe us-central1 --flatten=quotas --format="table(quotas.metric,quotas.limit,quotas.usage)" | grep -i -E "A100|L4|H100"
uv sync && uv run cvs-d1 deploy gcp machines
```

The quota is the ceiling of everything below: `GPUS_ALL_REGIONS` and the regional quota of the GPU family
(`NVIDIA_A100_80GB_GPUS` for `a2-ultragpu-1g`) bound how many VMs can exist, whatever `--max` says.

The VM runs **committed** code. `up` refuses to deploy when files the server needs have uncommitted changes; commit
them or pass `--ref <commit>`.

## 1. See the commands, create nothing

```bash
uv run cvs-d1 deploy gcp up --name first --base gemma-4-e4b --accelerator a100 --dry-run
```

Prints the `gcloud` commands in order. Nothing is created and nothing is billed.

## 2. One VM, one GPU

```bash
uv run cvs-d1 deploy gcp up --name first --base gemma-4-e4b --accelerator a100 --max-hours 8
```

- `--base` is `gemma-4-e4b`, `gemma-4-12b` or `gemma-4-26b-a4b`. The command refuses a base that does not fit the
  machine's GPU memory. The memory for 12B and 26B is estimated (2 bytes per weight plus activations), not measured.
- `--accelerator a100` picks `a2-ultragpu-1g` (one A100, 80 GB), where every base fits. `--machine-type` names
  another machine; one VM always holds one GPU.
- `--max-hours 8` makes Google delete the VM after 8 hours, as a cost cap.
- The VM downloads the base from Hugging Face. When that repository asks for a login, `export HF_TOKEN=...` before
  `up` (the token travels as instance metadata, not in the boot script). On a network that cannot reach
  huggingface.co, pass `--models-from gs://bucket/hf-cache`, a copy of a Hugging Face cache.

The command prints the endpoint and a new API key, then waits for `/health` (up to 40 minutes). The first boot
installs the packages and downloads the model; how long that takes on GCP is not measured yet. Write down the
time from launch to healthy: step 4 needs it.

```bash
uv run cvs-d1 deploy gcp status --name first        # state of the VM and whether /health answers
```

## 3. Measure one VM

This is the number the fleet is sized with. Use the batch tool against the single VM:

```bash
cd tools/cvs-d1-batch && go build -o cvs-d1-batch . && cd -
export CVS_D1_API_KEY=sj-...                        # the key step 2 printed
tools/cvs-d1-batch/cvs-d1-batch -url http://VM_IP:8000 -out trial.jsonl -limit 2000 -concurrency 64 examples-000.jsonl.gz
cat trial.jsonl.summary.json
```

Read three numbers in the summary:

- `requests_ok` divided by `elapsed_seconds`: the requests per second one VM sustained. This is `--rps-per-instance`.
- `latency_ms.p99`: what the slowest requests took.
- `http_statuses`: a count of `529` means the VM said it was busy and the tool backed off, which is the expected
  behaviour at the limit, not an error.

Then the arithmetic for the full run: lines to send ÷ (lines per second of one VM × number of VMs) = seconds.

## 4. The fleet

```bash
uv run cvs-d1 deploy gcp group up --name fleet --regions us-central1,us-east1 \
  --min 10 --max 10 --rps-per-instance 6 --base gemma-4-e4b --accelerator a100
```

One autoscaling group per region, all behind one address. `--min` and `--max` are **per region**: the line above
asks for 20 VMs.

- For a batch job set `--min` equal to `--max`. A new VM takes as long to be ready as the one in step 2, so a
  group that has to grow during the run spends that time growing. A fleet of fixed size is ready once.
- For standing traffic let it scale: `--min 2 --max 100` grows a group when its VMs pass `--target` (default 0.7)
  of `--rps-per-instance`, and shrinks it after the load falls.
- VMs accept traffic only from Google's load balancer. Clients reach the balancer's address with the API key.
- The fleet does not serve the fine-tuning routes: a job would train on one VM and its model would exist only there.
  Train on one box (step 6) and serve the result with `--adapter gs://...`.

`group up` waits up to 60 minutes for the first healthy answer through the balancer.

```bash
uv run cvs-d1 deploy gcp group status --name fleet  # VMs per region, whether each group is stable, health
```

## 5. The batch

```bash
tools/cvs-d1-batch/cvs-d1-batch -url http://FLEET_ADDRESS -out results.jsonl -concurrency 600 examples-*.jsonl.gz
```

`-concurrency` near 30 times the number of VMs. A progress line is printed every 5 seconds. If the run stops for any
reason, the same command with `-resume` continues where it was and sends no line twice. Formats, files and exit codes:
[tools/cvs-d1-batch/README.md](../tools/cvs-d1-batch/README.md).

## 6. A LoRA on a multi-GPU box

`scripts/train/gemma_e4b.sh` trains a LoRA for a Gemma 4 base; the base is its 4th argument. On a box with several
GPUs (an `a4-highgpu-8g` has 8 B200), one run per GPU:

```bash
CUDA_VISIBLE_DEVICES=0 nohup bash scripts/train/gemma_e4b.sh lora_e4b TRAIN.jsonl.gz - gemma-4-e4b     > e4b.log 2>&1 &
CUDA_VISIBLE_DEVICES=1 nohup bash scripts/train/gemma_e4b.sh lora_12b TRAIN.jsonl.gz - gemma-4-12b     > 12b.log 2>&1 &
CUDA_VISIBLE_DEVICES=2 nohup bash scripts/train/gemma_e4b.sh lora_26b TRAIN.jsonl.gz - gemma-4-26b-a4b > 26b.log 2>&1 &
```

Each run first scores the bare base on `data/eval.jsonl` and refuses to train when the score is too low (a wrong
chat template or readout shows there, before any GPU hour is spent). No Gemma LoRA has been trained with this script
yet, on any base: the first run is the test of the script too. `deploy gcp` does not create this box.

To serve the result: copy `runs/<name>` to a bucket and pass it as `--adapter gs://bucket/runs/<name>` to `up` or
`group up`.

## 7. Remove everything

```bash
uv run cvs-d1 deploy gcp group down --name fleet
uv run cvs-d1 deploy gcp down --name first
uv run cvs-d1 deploy gcp list                       # must print []
```

`down` removes every resource it created. If one delete fails, it says which, keeps the state file and exits with an
error: run it again. A fleet left up bills for every VM, every hour.

## When something goes wrong

| what you see | what it means | what to do |
|---|---|---|
| `the VM runs committed code, and these changes are not committed` | the deploy packs a commit, and the working tree differs | commit, or `--ref <commit>` |
| `Quota 'GPUS_ALL_REGIONS' exceeded` or `QUOTA_EXCEEDED` on `up` | the project may not hold that many GPUs | nothing was left behind; ask for quota, or use a machine type whose quota exists (`deploy gcp machines`) |
| `ZONE_RESOURCE_POOL_EXHAUSTED` | Google has no such GPU free in that zone now | another `--zone` (`up`) or more `--regions` (`group up`) |
| `needs about 40 GB of GPU memory; ... has 24 GB` | the base does not fit that machine | the message lists the machines that fit |
| `a3-highgpu-1g is sold as Spot only` | Google's rule for the one-GPU H100 machine | add `--spot`, or use an A100 |
| `up` waits and `/health` never answers | the boot script failed, or the model download is refused | `gcloud compute ssh cvs-d1-NAME --zone ZONE --command "sudo tail -50 /var/log/cvs-d1-setup.log"`; a 401 or 403 from huggingface.co there means the download needs `HF_TOKEN`, or the network blocks it (`--models-from`) |
| `group status` shows instances but `healthy: false` | the VMs are still installing, or the health check cannot reach port 8000 | wait the boot time of step 2; then read the same log on one VM of the group |
| the group stays below `--max` under load | quota, or `--rps-per-instance` set higher than one VM delivers, so the balancer never sees the VMs as full | check quota; set `--rps-per-instance` to the measured number (a new `group up`) |
| batch tool: `STOPPED: HTTP 401 ...` | wrong or missing key | `export CVS_D1_API_KEY=...` with the key `up` printed (`deploy gcp status --name NAME` shows it) |
| batch tool: `STOPPED: HTTP 404 ...` | the URL is not a cvs-d1 server (a fleet address has no `:8000`; a single VM does), or a line names a model this server does not have (the message says which) | fix `-url`, or the `model` field |
| batch tool: many `529` or `503`, `concurrency_final` far below `-concurrency` | the fleet is the limit | more VMs, or accept the rate; no line is lost |
| batch tool: lines in the errors file with `"permanent": true` | the server rejected those lines (422), with its reason in `error` | fix the input lines, then `-resume -retry-rejected` |
| batch tool: `... exists and is not empty` | a results file from an earlier run is there | `-resume` to continue it, or another `-out` |
| `'NAME' is NOT fully removed` | a delete failed | run the same `down` again; the message lists what is left |
