"""The GCP deployment: the boot script, the machine choice and the exact gcloud commands (no GCP call is made).

test_commands_pass_gclouds_own_parser runs every command through the real gcloud argument parser with an empty
configuration (no account: nothing can reach GCP); it is skipped where gcloud is not installed or CVS_D1_GCLOUD_PARSE
is not set, because it takes about a second per command.
"""

import json
import os
import shlex
import shutil
import subprocess

import pytest

from cvs_d1 import cli
from cvs_d1.deploy import gcp


@pytest.fixture
def offline(tmp_path, monkeypatch):
    """State in a temp folder, the source archive faked, and gcloud replaced by a recorder that can fail on demand."""
    calls, fail = [], []
    monkeypatch.setattr(gcp, "STATE", tmp_path / "state")
    monkeypatch.setattr(gcp, "_pack_source", lambda ref, out, repo=None: out.write_bytes(b"x") and "c0ffee" * 6 + "abcd")
    monkeypatch.setattr(gcp, "_healthy", lambda url: True)

    def run(cmd, **kw):
        calls.append(cmd)
        bad = any(all(w in cmd for w in words) for words in fail)
        out = "10.0.0.9" if "describe" in cmd else ""
        return subprocess.CompletedProcess(cmd, 1 if bad else 0, stdout=out, stderr="quota" if bad else "")

    monkeypatch.setattr(gcp.subprocess, "run", run)
    return calls, fail


def flat(commands):
    return [" ".join(map(str, c)) for c in commands]


def test_the_boot_script_holds_no_secret_and_installs_once():
    script = gcp.startup_script("gemma-4-e4b", fine_tuning=True)
    assert script.startswith("#!/bin/bash") and "sj-" not in script and "hf_" not in script
    assert "API_KEY=$(meta cvs-d1-api-key)" in script and "SOURCE=$(meta cvs-d1-source)" in script  # secrets come from metadata
    assert "if [ ! -f /opt/cvs-d1/.installed ]" in script and "touch /opt/cvs-d1/.installed" in script  # GCE reruns it on every boot
    assert "uv sync --frozen --no-dev --extra serve --extra gpu" in script and "git clone" not in script
    assert f"cvs-d1 serve --host 0.0.0.0 --port {gcp.PORT} --base gemma-4-e4b --fine-tuning --home /opt/cvs-d1/state" in script
    assert "--fine-tuning" not in gcp.startup_script("gemma-4-e4b") and "--adapter" not in script


def test_the_boot_script_serves_an_adapter_and_can_run_without_hugging_face():
    script = gcp.startup_script("gemma-4-12b", adapter="gs://b/loras/e4b/", models_from="gs://b/hf")
    assert "gcloud storage cp -r 'gs://b/loras/e4b/*' /opt/cvs-d1/adapter/" in script
    assert "--base gemma-4-12b --adapter /opt/cvs-d1/adapter" in script
    assert "gcloud storage rsync -r gs://b/hf /opt/cvs-d1/hf" in script and "Environment=HF_HUB_OFFLINE=1" in script
    assert "snapshot_download" not in script and "snapshot_download" in gcp.startup_script("gemma-4-e4b")


def test_one_gpu_per_machine_and_the_base_must_fit():
    assert all(gpu.startswith("1x ") for gpu, *_ in gcp.MACHINES.values())  # 1 VM = 1 GPU
    assert gcp.machine_for("a2-ultragpu-1g", "a100") == "a2-ultragpu-1g" == gcp.machine_for()  # the documented command; the default
    assert gcp.machine_for(accelerator="l4") == "g2-standard-8"
    for base in gcp.BASES:
        assert gcp.machine_for(base=base) == "a2-ultragpu-1g"  # every base fits the default
    assert gcp.machine_for(base="gemma-4-12b", machine_type="a2-highgpu-1g") == "a2-highgpu-1g"
    with pytest.raises(SystemExit, match="needs about 80 GB"):
        gcp.machine_for(base="gemma-4-26b-a4b", machine_type="a2-highgpu-1g")
    with pytest.raises(SystemExit, match=r"needs about 40 GB.*a2-highgpu-1g, a2-ultragpu-1g"):
        gcp.machine_for(base="gemma-4-12b", accelerator="l4")
    with pytest.raises(SystemExit, match="carries 1x A100"):
        gcp.machine_for("a2-ultragpu-1g", "l4")
    with pytest.raises(SystemExit, match="add --spot"):
        gcp.machine_for(accelerator="h100")
    assert gcp.machine_for(accelerator="h100", spot=True) == "a3-highgpu-1g"
    with pytest.raises(SystemExit, match="unknown machine type"):
        gcp.machine_for("n1-standard-4")


def test_the_three_sizes():
    assert [gcp.machine_for(size=s) for s in ("forte", "Normal-Lobisomem", "Marcus das Máquinas")] == [
        "g2-standard-8", "a2-highgpu-1g", "a2-ultragpu-1g"]  # fmt: skip
    assert gcp.machine_for(size="normal-forte") == "g2-standard-8"
    with pytest.raises(SystemExit, match="unknown --size"):
        gcp.machine_for(size="gigante")
    with pytest.raises(SystemExit, match="needs about 80 GB"):
        gcp.machine_for(size="forte", base="gemma-4-26b-a4b")
    helps = cli.main.__globals__["argparse"].ArgumentParser  # --size stays out of --help
    assert helps is not None
    with pytest.raises(SystemExit):
        cli.main(["deploy", "gcp", "--help"])


def test_size_is_not_advertised(capsys):
    with pytest.raises(SystemExit):
        cli.main(["deploy", "gcp", "--help"])
    out = capsys.readouterr().out
    assert "--size" not in out and "--machine-type" in out and "--regions" in out


def test_dry_run_prints_the_documented_command_and_creates_nothing(offline, capsys):
    calls, _ = offline
    cli.main(
        ["deploy", "gcp", "up", "--project", "p", "--machine-type", "a2-ultragpu-1g", "--fine-tuning", "--accelerator", "a100", "--dry-run"]
    )
    out = capsys.readouterr().out.splitlines()
    assert calls == [] and not gcp.STATE.exists()  # no gcloud, no git, no state file
    assert [line.split()[1:4] for line in out] == [
        ["storage", "buckets", "create"], ["storage", "cp", out[1].split()[3]], ["compute", "firewall-rules", "create"],
        ["compute", "instances", "create"]]  # fmt: skip
    create = shlex.split(out[3])
    assert "--machine-type=a2-ultragpu-1g" in create and f"--image-family={gcp.IMAGE_FAMILY}" in create
    assert "--maintenance-policy=TERMINATE" in create and "--project" in create and create[-1] == "--quiet"
    assert not any("sj-" in word for line in out for word in shlex.split(line))  # the key travels in a file, never in a command line


def test_up_records_the_endpoint_and_the_key(offline):
    calls, _ = offline
    rec = gcp.up("t", "p", zone="us-east1-b", size="lobisomem", base="gemma-4-12b", max_hours=2, allow_cidr="10.0.0.0/8")
    assert rec["endpoint"] == f"http://10.0.0.9:{gcp.PORT}" and rec["ready"] and rec["api_key"].startswith("sj-")
    assert rec["machine_type"] == "a2-highgpu-1g" and rec["commit"].startswith("c0ffee")
    saved = json.loads((gcp.STATE / "gcp-t.json").read_text())
    assert saved["api_key"] == rec["api_key"] and "commands" not in saved and (gcp.STATE / "gcp-t.json").stat().st_mode & 0o777 == 0o600
    create = next(c for c in calls if "instances" in c and "create" in c)
    assert "--zone=us-east1-b" in create and "--max-run-duration=7200s" in create and "--instance-termination-action=DELETE" in create
    assert "--source-ranges=10.0.0.0/8" in next(c for c in calls if "firewall-rules" in c)
    with pytest.raises(SystemExit, match="exists"):
        gcp.up("t", "p")
    assert gcp.listing()[0]["name"] == "t" and gcp.status("t")["healthy"]
    gcp.down("t")
    assert not (gcp.STATE / "gcp-t.json").exists() and any("instances" in c and "delete" in c for c in calls)


def test_a_failed_launch_leaves_nothing_behind(offline):
    """No quota (instances create fails): the firewall rule and the uploaded source are removed, no state is written."""
    calls, fail = offline
    fail.append(("instances", "create"))
    with pytest.raises(SystemExit, match="quota"):
        gcp.up("t", "p")
    done = flat(calls)
    assert any("firewall-rules delete cvs-d1-t" in c for c in done) and any("storage rm gs://p-cvs-d1/t/src-" in c for c in done)
    assert not list(gcp.STATE.glob("*")) if gcp.STATE.exists() else True


def test_a_fleet_is_one_group_per_region_behind_one_balancer(offline):
    calls, _ = offline
    rec = gcp.group_up("f", "p", regions=["us-central1", "us-east1"], min_replicas=2, max_replicas=100, target=0.7, rps_per_instance=5)
    done = flat(calls)
    assert rec["endpoint"] == "http://10.0.0.9" and rec["regions"] == ["us-central1", "us-east1"]
    for region in rec["regions"]:
        create = next(c for c in done if f"managed create cvs-d1-f-{region} --region={region} --template=cvs-d1-f --size=2" in c)
        # a GPU machine type is not in every zone of a region: without these two flags GCP refuses the group (seen on a real project)
        assert "--target-distribution-shape=ANY" in create and "--instance-redistribution-type=NONE" in create
        assert any(
            f"managed set-autoscaling cvs-d1-f-{region} --region={region} --min-num-replicas=2 --max-num-replicas=100"
            " --target-load-balancing-utilization=0.7" in c for c in done)  # fmt: skip
        assert any(
            f"add-backend cvs-d1-f --global --instance-group=cvs-d1-f-{region}" in c and "--max-rate-per-instance=5" in c for c in done
        )
    assert sum("forwarding-rules create" in c for c in done) == 1 and sum("backend-services create" in c for c in done) == 1
    firewall = next(c for c in done if "firewall-rules create" in c)
    assert gcp.HEALTH_CHECK_RANGES in firewall and "0.0.0.0/0" not in firewall  # VMs take traffic from the balancer only
    template = next(c for c in calls if "instance-templates" in c)
    assert "--machine-type=a2-ultragpu-1g" in template and "--max-run-duration" not in " ".join(map(str, template))
    order = [next(i for i, c in enumerate(done) if key in c) for key in (
        "instance-templates create", "health-checks create", "backend-services create", "managed create", "url-maps create",
        "target-http-proxies create", "forwarding-rules create")]  # fmt: skip
    assert order == sorted(order)
    assert gcp.group_status("f")["healthy"]

    calls.clear()
    gcp.down("f")  # `down` on a fleet's name removes the fleet, front to back
    done = flat(calls)
    order = [next(i for i, c in enumerate(done) if key in c) for key in (
        "forwarding-rules delete", "target-http-proxies delete", "url-maps delete", "backend-services delete",
        "managed delete cvs-d1-f-us-central1", "managed delete cvs-d1-f-us-east1", "health-checks delete",
        "instance-templates delete", "firewall-rules delete")]  # fmt: skip
    assert order == sorted(order) and not (gcp.STATE / "gcp-f.json").exists()


def test_a_fleet_that_failed_halfway_can_still_be_removed(offline):
    calls, fail = offline
    fail.append(("backend-services", "create"))
    with pytest.raises(SystemExit):
        gcp.group_up("f", "p", regions=["us-central1"])
    assert (gcp.STATE / "gcp-f.json").exists()  # written before the first resource
    fail.clear()
    gcp.group_down("f")
    assert not (gcp.STATE / "gcp-f.json").exists() and any("instance-templates" in c and "delete" in c for c in calls)


@pytest.mark.parametrize(
    "kw, message",
    [
        ({"min_replicas": 0}, "--min"),
        ({"min_replicas": 7, "max_replicas": 6}, "--min"),
        ({"target": 1.5}, "--target"),
        ({"rps_per_instance": 0}, "--target"),
        ({"regions": ["us-central1", "us-central1"]}, "--regions"),
        ({"regions": []}, "--regions"),
    ],
)
def test_fleet_arguments_are_checked_before_anything_is_created(offline, kw, message):
    calls, _ = offline
    with pytest.raises(SystemExit, match=message):
        gcp.group_up("f", "p", **kw)
    assert calls == []


def _scripted(monkeypatch, replies):
    """gcloud replaced by a script: replies maps a few words of a command to a list of (returncode, stderr), one per call."""
    calls = []
    monkeypatch.setattr(gcp.time, "sleep", lambda s: None)

    def run(cmd, **kw):
        calls.append(cmd)
        for words, queue in replies.items():
            if all(w in cmd for w in words) and queue:
                code, err = queue.pop(0)
                return subprocess.CompletedProcess(cmd, code, stdout="", stderr=err)
        return subprocess.CompletedProcess(cmd, 0, stdout="", stderr="")

    monkeypatch.setattr(gcp.subprocess, "run", run)
    return calls


def test_a_dropped_connection_is_retried(monkeypatch, capsys):
    """Seen on a real project: 'gcloud crashed (ConnectionError)' in the middle of `group up`. The command runs again; a
    create whose first attempt did reach Google answers 'already exists' on the second, and that counts as done."""
    crash = (1, "ERROR: gcloud crashed (ConnectionError): ('Connection aborted.', RemoteDisconnected('Remote end closed'))")
    calls = _scripted(monkeypatch, {("add-backend",): [crash, (0, "Updated")], ("url-maps", "create"): [crash, (1, "already exists")],
                                    ("health-checks",): [crash, crash, crash]})  # fmt: skip
    g = gcp.Runner("p")
    g("compute", "backend-services", "add-backend", "x")
    g("compute", "url-maps", "create", "x")
    assert len(calls) == 4 and not g.failed
    busy = (1, "ERROR: Some requests did not succeed:\n - The resource 'projects/p/global/backendServices/x' is not ready")
    calls[:] = _scripted(monkeypatch, {("backend-services", "delete"): [busy, (0, "Deleted")]})  # also seen for real
    g("compute", "backend-services", "delete", "x")
    calls = _scripted(monkeypatch, {("add-backend",): [], ("url-maps", "create"): [], ("health-checks",): [crash, crash, crash]})
    with pytest.raises(SystemExit, match="ConnectionError"):  # three attempts, then it gives up
        g("compute", "health-checks", "create", "x")
    assert len(calls) == 3
    with pytest.raises(SystemExit, match="quota"):  # any other failure is not retried
        _scripted(monkeypatch, {("create",): [(1, "quota")]}) is not None and gcp.Runner("p")("compute", "instances", "create", "x")


def test_down_keeps_the_state_when_a_delete_fails(tmp_path, monkeypatch):
    """A VM that could not be deleted must not be forgotten: the state file stays and the failed command is named. A
    resource that is already gone is not a failure."""
    monkeypatch.setattr(gcp, "STATE", tmp_path)
    rec = {"name": "t", "kind": "vm", "project": "p", "zone": "us-central1-a", "instance": "cvs-d1-t", "source": "gs://b/t/src.tar.gz"}
    gcp._save("t", rec)
    crash = (1, "ERROR: gcloud crashed (ConnectionError)")
    _scripted(monkeypatch, {("instances", "delete"): [crash, crash, crash], ("firewall-rules",): [(1, "The resource 'x' was not found")]})
    with pytest.raises(SystemExit, match=r"(?s)NOT fully removed.*instances delete cvs-d1-t"):
        gcp.down("t")
    assert (tmp_path / "gcp-t.json").exists()
    _scripted(monkeypatch, {("firewall-rules",): [(1, "was not found")], ("storage", "rm"): [(1, "The following URLs matched no objects")]})
    gcp.down("t")  # the second run finds everything gone or deletable
    assert not (tmp_path / "gcp-t.json").exists()

    gcp._save("f", {"name": "f", "kind": "group", "project": "p", "regions": ["us-central1"], "source": "gs://b/f/src.tar.gz"})
    _scripted(monkeypatch, {("managed", "delete"): [(1, "Some requests did not succeed: resource is in use")]})
    with pytest.raises(SystemExit, match=r"(?s)NOT fully removed.*managed delete cvs-d1-f-us-central1"):
        gcp.group_down("f")
    assert (tmp_path / "gcp-f.json").exists()


def test_project_is_required(offline):
    with pytest.raises(SystemExit, match="--project"):
        gcp.up("t", None)
    with pytest.raises(SystemExit, match="--project"):
        gcp.group_up("f", "")
    with pytest.raises(SystemExit, match="no GCP deployment named"):
        gcp.down("missing")


def test_the_project_comes_from_gcloud_when_it_is_not_given(offline, monkeypatch):
    """`gcloud config set project X`, as the runbook says, is enough. The first command once stopped at "--project is
    required": only the flag and CLOUDSDK_CORE_PROJECT were read."""
    recorder = gcp.subprocess.run

    def run(cmd, **kw):
        if cmd[:4] == ["gcloud", "config", "get-value", "project"]:
            return subprocess.CompletedProcess(cmd, 0, stdout="my-proj\n", stderr="")
        return recorder(cmd, **kw)

    monkeypatch.setattr(gcp.subprocess, "run", run)
    assert gcp.up("t", None, dry_run=True)["project"] == "my-proj"
    assert gcp.group_up("f", "", dry_run=True)["project"] == "my-proj"
    assert gcp.up("t2", "given", dry_run=True)["project"] == "given"  # the flag wins

    monkeypatch.setattr(gcp.subprocess, "run", lambda cmd, **kw: subprocess.CompletedProcess(cmd, 0, stdout="(unset)\n", stderr=""))
    assert gcp._default_project() is None

    def no_gcloud(cmd, **kw):
        raise FileNotFoundError("gcloud")

    monkeypatch.setattr(gcp.subprocess, "run", no_gcloud)
    assert gcp._default_project() is None


def test_group_dry_run_from_the_command_line(offline, capsys):
    cli.main(
        ["deploy", "gcp", "group", "up", "--project", "p", "--name", "f", "--regions", "us-central1,us-east1", "--max", "100", "--dry-run"]
    )
    out = capsys.readouterr().out
    assert out.count("managed create") == 2 and "--max-num-replicas=100" in out and not gcp.STATE.exists()
    with pytest.raises(SystemExit, match="group up"):
        cli.main(["deploy", "gcp", "group", "--project", "p"])


@pytest.mark.skipif(
    not (shutil.which("gcloud") and os.environ.get("CVS_D1_GCLOUD_PARSE")), reason="set CVS_D1_GCLOUD_PARSE=1 with gcloud installed"
)
def test_commands_pass_gclouds_own_parser(tmp_path, monkeypatch):
    """gcloud rejects an unknown flag or a bad value before it looks for credentials: with an empty configuration every
    command must fail on the missing account, never on its arguments."""
    monkeypatch.setattr(gcp, "STATE", tmp_path / "state")
    stub = tmp_path / "stub"
    stub.write_text("x")
    commands = gcp.up("t", "p", fine_tuning=True, max_hours=1, dry_run=True)["commands"]
    commands += gcp.up("s", "p", accelerator="h100", spot=True, dry_run=True)["commands"]
    commands += gcp.group_up("f", "p", regions=["us-central1", "us-east1"], dry_run=True)["commands"]
    gcp._save("t", {"name": "t", "kind": "vm", "project": "p", "zone": "us-central1-a", "instance": "cvs-d1-t", "source": "gs://b/x"})
    gcp._save("f", {"name": "f", "kind": "group", "project": "p", "regions": ["us-central1"], "source": "gs://b/x"})
    commands += gcp.down("t", dry_run=True)["commands"] + gcp.group_down("f", dry_run=True)["commands"]
    env = os.environ | {"CLOUDSDK_CONFIG": str(tmp_path / "cfg"), "CLOUDSDK_CORE_DISABLE_PROMPTS": "1"}
    bad = []
    for cmd in commands:
        cmd = [str(w) for w in cmd]
        cmd = [
            "--metadata-from-file=" + ",".join(f"{kv.split('=')[0]}={stub}" for kv in w.split("=", 1)[1].split(","))
            if w.startswith("--metadata-from-file=") else (str(stub) if w.endswith("src.tar.gz") and not w.startswith("gs://") else w)
            for w in cmd
        ]  # fmt: skip
        r = subprocess.run(cmd, env=env, text=True, capture_output=True, timeout=120)
        if "active account" not in r.stderr and "credential" not in r.stderr.lower():
            bad.append((shlex.join(cmd), r.stderr.strip()[-400:]))
    assert not bad, bad


def _repo(tmp_path):
    """A small git repository holding the files a deployment packs."""
    repo = tmp_path / "repo"
    (repo / "src").mkdir(parents=True)
    for name in ("pyproject.toml", "uv.lock", "README.pypi.md", "LICENSE", "src/a.py"):
        (repo / name).write_text(name)
    git = lambda *a: subprocess.run(["git", "-C", str(repo), "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", *a],
                                    check=True, capture_output=True, text=True).stdout.strip()  # fmt: skip
    git("init", "-q")
    git("add", ".")
    git("commit", "-q", "-m", "one")
    return repo, git


def test_the_archive_is_the_commit_and_uncommitted_changes_stop_the_deploy(tmp_path):
    repo, git = _repo(tmp_path)
    out = tmp_path / "src.tar.gz"
    assert gcp._pack_source("HEAD", out, repo) == git("rev-parse", "HEAD")
    names = subprocess.run(["tar", "-tzf", str(out)], check=True, capture_output=True, text=True).stdout.split()
    assert {"pyproject.toml", "uv.lock", "README.pypi.md", "LICENSE", "src/a.py"} <= set(names)

    (repo / "src" / "a.py").write_text("changed")  # an edit that is not committed would not reach the VM
    with pytest.raises(SystemExit, match=r"(?s)not committed.*src/a\.py.*--ref"):
        gcp._pack_source("HEAD", out, repo)
    first = git("rev-parse", "HEAD")
    assert gcp._pack_source(first, out, repo) == first  # naming a commit deploys that commit, whatever the working tree holds
    git("checkout", "-q", "--", "src/a.py")

    (repo / "src" / "new.py").write_text("x")  # a new file that was never added counts too
    with pytest.raises(SystemExit, match=r"(?s)not committed.*src/new\.py"):
        gcp._pack_source("HEAD", out, repo)
    (repo / "src" / "new.py").unlink()

    (repo / "notes.txt").write_text("x")  # a file the VM does not use is no reason to stop
    assert gcp._pack_source("HEAD", out, repo) == first


def test_a_commit_without_a_file_the_server_needs_is_refused_with_the_reason(tmp_path):
    repo, git = _repo(tmp_path)
    git("rm", "-q", "LICENSE")
    git("commit", "-q", "-m", "no licence")
    with pytest.raises(SystemExit, match=r"(?s)cannot pack commit.*LICENSE"):
        gcp._pack_source("HEAD", tmp_path / "o.tar.gz", repo)
    with pytest.raises(SystemExit, match="is not a commit"):
        gcp._pack_source("nope", tmp_path / "o.tar.gz", repo)
