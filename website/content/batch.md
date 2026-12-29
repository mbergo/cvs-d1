`cvs-d1-batch` sends JSONL files of any size to a cvs-d1 server or fleet and writes one result line per input line. It is one Go binary with no dependencies. It reads files as a stream, so memory use does not grow with the input.

It is tested against a server that fails on purpose (busy answers, dropped connections, a wrong key, a results file cut by a kill) and against the repository's real HTTP server with a stand-in model. Its speed against GPUs is not measured yet: the first number comes from your first VM.

## Build and run

```bash
cd tools/cvs-d1-batch
go build -o cvs-d1-batch .

export CVS_D1_API_KEY="the-key-your-deployment-printed"

# A first try: 200 lines.
./cvs-d1-batch -url http://YOUR_ENDPOINT -out results.jsonl -limit 200 part-000.jsonl.gz

# The full run. -resume makes the same command safe to repeat.
./cvs-d1-batch -url http://YOUR_ENDPOINT -out results.jsonl -resume -concurrency 600 part-*.jsonl.gz
```

A fleet's address has no port. A single VM is `http://VM_IP:8000`.

## Input

One JSON object per line, in `.jsonl` or `.jsonl.gz` files. A line is an API request, the same body you would POST to `/v1/systemone`:

```json
{"id": "ticket-4411", "state": "I was charged twice.", "questions": {"refund": {"type": "noul", "instructions": "Does the customer want a refund?"}}}
```

Only `model`, `state` and `questions` are forwarded. Other fields on the line, such as your own id, stay with the result.

## Output

Three files are written next to `-out`:

| File | Holds |
|---|---|
| `results.jsonl` | One line per answered input line: `file`, `line`, `id`, `status`, `ms`, `attempts`, `response` |
| `results.jsonl.errors.jsonl` | The lines that were not answered, each with the reason |
| `results.jsonl.summary.json` | Lines and decisions per second, latency p50, p90 and p99, retries, HTTP statuses |

Result lines are written as answers arrive, not in input order. `file` and `line` identify the input line.

## What it does when the fleet is busy

- It keeps up to `-concurrency` requests in flight. The number starts at 8, grows while the server answers, and is halved when the server says it is busy or a request times out. The tool follows an autoscaling fleet up and down.
- A busy or failed request is sent again, up to 12 times, waiting longer each time and never less than the server's `Retry-After`.
- A line the server rejects (HTTP 422) goes to the errors file with the server's reason. The run goes on.
- A wrong key or address (HTTP 401, 403, 404) stops the run at once.
- Ctrl-C finishes the requests in flight, then stops.
- `-resume` skips every line already answered, so a stopped or killed run continues where it was and sends no line twice.

Set `-concurrency` near 30 times the number of VMs you expect. After a run, compare `concurrency_final` in the summary with `-concurrency`: if it ended far below, the fleet was the limit.

Exit codes: `0` every line answered, `1` some lines are in the errors file, `2` the run could not start or the server stopped it, `130` interrupted.
