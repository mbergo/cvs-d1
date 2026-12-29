The repository includes a Google Cloud lifecycle command: one GPU VM with one command, or a fleet of them behind one address that grows and shrinks with the load. **Provisioning creates billable resources.** Check the current price and your GPU quota before you start.

**What is proven.** On 2026-12-28 every step was run against a real project that has no GPU quota: Google accepted each command, a two-region fleet was created and removed, and a launch refused for quota left nothing behind. No VM with a GPU has started yet, so the first boot and the first request through the load balancer are still to be shown on a project with quota. Treat your first VM as the test.

## Choose a machine

One VM holds one GPU and one server. Capacity grows by adding VMs, never GPUs per VM.

| Machine type | GPU | For |
|---|---|---|
| `g2-standard-8` | L4, 24 GB | The cheapest GPU and the easiest quota to get in bulk |
| `a2-highgpu-1g` | A100, 40 GB | Mid-size bases, longer texts |
| `a2-ultragpu-1g` (default) | A100, 80 GB | Every base fits; long texts; fine-tuning next to serving |
| `a3-highgpu-1g` | H100, 80 GB | Fastest; Google sells the one-GPU H100 as Spot only, so add `--spot` |

`cvs-d1 deploy gcp machines` prints this list with the prices the project recorded. Use Google's pricing page for the live price in your region.

Pick the base model with `--base`: `gemma-4-e4b` (default), `gemma-4-12b` or `gemma-4-26b-a4b`. The command refuses a base that does not fit the machine's GPU memory and names the machines that do. The memory figures for 12B and 26B are estimates; only E4B is measured.

## Deploy one VM

Install and log in to the `gcloud` CLI, then run from a checkout of the repository. The VM runs **committed** code: the command stops if files the server needs have uncommitted changes.

```bash
gcloud auth login && gcloud config set project YOUR_PROJECT
uv sync

# Print the gcloud commands. Nothing is created.
uv run cvs-d1 deploy gcp up --name trial --base gemma-4-e4b --accelerator a100 --dry-run

# Create the VM. Google deletes it after 8 hours.
uv run cvs-d1 deploy gcp up --name trial --base gemma-4-e4b --accelerator a100 --max-hours 8
```

The command prints an endpoint and a new API key, then waits for the server to answer, up to 40 minutes. The first boot installs the packages and downloads the model. How long that takes on Google Cloud is not measured yet.

```bash
uv run cvs-d1 deploy gcp status --name trial
uv run cvs-d1 deploy gcp list
```

Deployment records, including the key, live under `~/.cvs-d1/deployments/`. On the VM, setup logs are in `/var/log/cvs-d1-setup.log`.

The helper serves HTTP on port 8000 and opens that port to `--allow-cidr` (default: everyone; the API key still applies). Put an HTTPS proxy in front of it before sending credentials over a public network.

## Deploy a fleet

```bash
uv run cvs-d1 deploy gcp group up --name fleet \
  --regions us-central1,us-east1 \
  --min 2 --max 100 \
  --rps-per-instance 6
```

This creates one autoscaling group per region and one global load balancer in front of all of them. `--min` and `--max` are per region. A group grows when its VMs pass 70% of `--rps-per-instance`, the request rate you trust one VM with. Measure that rate on a single VM first; the default of 8 is a placeholder, not a measurement.

The VMs accept traffic only from Google's load balancer. Clients call the balancer's address with the API key.

For a batch job, set `--min` equal to `--max`. A new VM needs the full first-boot time before it serves, so a fleet of fixed size is ready once, while a fleet that must grow during the run spends that time growing.

The fleet does not serve the fine-tuning routes. Train on one machine, copy the adapter to a bucket, and serve it with `--adapter gs://...`.

```bash
uv run cvs-d1 deploy gcp group status --name fleet
```

To send a large workload through the fleet, use the [batch tool](/docs/batch/).

## Tear down

```bash
uv run cvs-d1 deploy gcp group down --name fleet
uv run cvs-d1 deploy gcp down --name trial
uv run cvs-d1 deploy gcp list
```

`down` removes every resource the command created. If a delete fails, it names what is left, keeps its record, and exits with an error: run it again. Always check your Google Cloud console afterward for anything billable created outside the helper.

Step-by-step order, sizing arithmetic, and what to do when a step fails: the GCP runbook in the repository, `docs/gcp_runbook.md`.

Provider references: [accelerator-optimized machines](https://cloud.google.com/compute/docs/accelerator-optimized-machines), [GPU quota](https://cloud.google.com/compute/resource-usage#gpu_quota), and [autoscaling on load-balancing serving capacity](https://cloud.google.com/compute/docs/autoscaler/scaling-load-balancing).
