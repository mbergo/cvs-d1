"""tools/cvs-d1-batch (Go) against this repository's real HTTP server with the fake scorer: the tool's requests are
accepted by the server's own validation and its answers come back on the right input line. No model quality is tested.
The Go tool's own tests (go test ./tools/cvs-d1-batch) cover retries, resume and stopping against a server that fails on
purpose; this file checks that the two sides agree on the request and answer shapes. Skipped when `go` is not installed."""

import json
import shutil
import socket
import subprocess
import threading
import time
from pathlib import Path

import pytest
import uvicorn

from cvs_d1.server.app import create_app
from tests.fakes import FakeScorer
from tests.server.test_app import EXAMPLE

ROOT = Path(__file__).resolve().parents[2]
pytestmark = pytest.mark.skipif(shutil.which("go") is None, reason="go is not installed")


@pytest.fixture(scope="module")
def tool(tmp_path_factory):
    out = tmp_path_factory.mktemp("bin") / "cvs-d1-batch"
    subprocess.run(["go", "build", "-o", str(out), "."], cwd=ROOT / "tools" / "cvs-d1-batch", check=True)
    return str(out)


@pytest.fixture(scope="module")
def base_url():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        port = s.getsockname()[1]
    server = uvicorn.Server(uvicorn.Config(create_app(FakeScorer(), api_keys=["secret"]), host="127.0.0.1", port=port, log_level="warning"))
    thread = threading.Thread(target=server.run, daemon=True)
    thread.start()
    deadline = time.time() + 10
    while not server.started:
        assert time.time() < deadline, "server did not start"
        time.sleep(0.02)
    yield f"http://127.0.0.1:{port}"
    server.should_exit = True
    thread.join(5)


def run(tool, base_url, out, *inputs, key="secret", extra=()):
    cmd = [tool, "-url", base_url, "-out", str(out), "-progress", "0", *extra, *map(str, inputs)]
    return subprocess.run(cmd, env={"CVS_D1_API_KEY": key, "PATH": "/usr/bin:/bin"}, capture_output=True, text=True, timeout=120)


def rows(path):
    return [json.loads(line) for line in Path(path).read_text().splitlines()]


def test_request_lines_get_the_servers_answers(tool, base_url, tmp_path):
    src = tmp_path / "requests.jsonl"
    lines = [{"id": f"t{i}", **EXAMPLE, "state": f"{EXAMPLE['state']} Ticket {i}."} for i in range(40)]
    src.write_text("".join(json.dumps(line) + "\n" for line in lines))
    done = run(tool, base_url, tmp_path / "out.jsonl", src)
    assert done.returncode == 0, done.stderr
    got = rows(tmp_path / "out.jsonl")
    assert sorted(r["line"] for r in got) == list(range(1, 41)) and not rows(tmp_path / "out.jsonl.errors.jsonl")
    for r in got:
        assert r["status"] == 200 and r["id"] == f"t{r['line'] - 1}"
        assert list(r["response"]["answers"]) == list(EXAMPLE["questions"]) and r["response"]["model"] == "cvs-d1-4b"
    summary = json.loads((tmp_path / "out.jsonl.summary.json").read_text())
    assert summary["lines_ok"] == 40 and summary["decisions"] == 40 * len(EXAMPLE["questions"]) and summary["input_tokens"] > 0


def test_question_lines_from_the_repositorys_data_are_scored(tool, base_url, tmp_path):
    data = ROOT / "data" / "eval.jsonl"
    if not data.exists() or data.read_bytes()[:7] == b"version":  # a Git LFS pointer, not the file
        pytest.skip("data/eval.jsonl is not checked out")
    n = len(data.read_text().splitlines())
    done = run(tool, base_url, tmp_path / "out.jsonl", data)
    assert done.returncode == 0, done.stderr
    got = rows(tmp_path / "out.jsonl")
    assert sorted(r["line"] for r in got) == list(range(1, n + 1)) and not rows(tmp_path / "out.jsonl.errors.jsonl")
    source = [json.loads(line) for line in data.read_text().splitlines()]
    for r in got:
        want = source[r["line"] - 1]
        assert r["id"] == want["id"] and r["target"] == want["target"] and "selected" in r["answer"]
        assert r["answer"]["type"] == want["question"]["type"] and isinstance(r["correct"], bool)
    summary = json.loads((tmp_path / "out.jsonl.summary.json").read_text())
    acc = summary["accuracy"]
    assert acc["scored"] == n and acc["correct"] == sum(r["correct"] for r in got)
    assert summary["requests_ok"] < n  # lines that share a state travelled in one request


def test_a_wrong_key_is_reported_and_nothing_is_written_as_answered(tool, base_url, tmp_path):
    src = tmp_path / "requests.jsonl"
    src.write_text(json.dumps(EXAMPLE) + "\n")
    done = run(tool, base_url, tmp_path / "out.jsonl", src, key="wrong")
    assert done.returncode == 2 and "401" in done.stderr
    assert not rows(tmp_path / "out.jsonl")


def test_a_line_the_server_rejects_carries_the_servers_reason(tool, base_url, tmp_path):
    src = tmp_path / "requests.jsonl"
    bad = {"state": "x", "questions": {"q": {"type": "nope", "instructions": "?"}}}
    src.write_text(json.dumps(EXAMPLE) + "\n" + json.dumps(bad) + "\n")
    done = run(tool, base_url, tmp_path / "out.jsonl", src)
    assert done.returncode == 1
    assert [r["line"] for r in rows(tmp_path / "out.jsonl")] == [1]
    (err,) = rows(tmp_path / "out.jsonl.errors.jsonl")
    assert err["line"] == 2 and err["status"] == 422 and err["permanent"] and err["error"]
