# cvs-d1-batch

Sends JSONL files of any size to a cvs-d1 server or fleet and writes one result line per input line. One static
binary, standard library only. It reads files as a stream, so six million lines use the same memory as six hundred.

```bash
cd tools/cvs-d1-batch && go build -o cvs-d1-batch .          # Go 1.22 or newer
export CVS_D1_API_KEY=sj-...                                 # the key `deploy gcp ... up` printed
./cvs-d1-batch -url http://FLEET_ADDRESS -out results.jsonl -limit 200 part-000.jsonl.gz     # a first try
./cvs-d1-batch -url http://FLEET_ADDRESS -out results.jsonl -resume -concurrency 600 part-*.jsonl.gz
```

## Input

One JSON object per line, in `.jsonl` or `.jsonl.gz` files (`-` reads stdin). Either shape, also mixed in one file:

```json
{"id": "t1", "state": "...", "questions": {"refund": {"type": "noul", "instructions": "..."}}}
{"id": "q1", "state": "...", "question": {"type": "binary", "instruction": "..."}, "target": true}
```

- The first is the API request ([docs/api.md](../../docs/api.md)). It goes to `/v1/systemone` as it is; only `model`,
  `state` and `questions` are forwarded, so extra fields on the line (an id, a label) are yours to keep.
- The second is this repository's data format. Lines that follow each other with the same `state` travel in one
  request to `/classify` (at most `-group`, default 64), so the state is read once. With a `target`, each result
  line says whether the answer matched and the summary reports the share correct.

## Output

Three files, next to `-out`:

| file | holds |
|---|---|
| `results.jsonl` | one line per answered input line: `file`, `line`, `id`, `status`, `ms`, `attempts`, and `response` (or `answer`, `target`, `correct`) |
| `results.jsonl.errors.jsonl` | the lines that were not answered, with the reason and whether a retry can help (`permanent`) |
| `results.jsonl.summary.json` | lines and decisions per second, latency p50/p90/p99, retries, HTTP statuses, accuracy |

Result lines are written as answers arrive, not in input order; `file` and `line` say which input line each one is.

## How it treats the fleet

- Up to `-concurrency` requests are in flight. The number starts at `-start` (8) and grows while the server answers.
  It is halved when the server says it is busy (429, 502, 503, 504, 529) or a request times out, then grows again. So
  the tool follows an autoscaling fleet up and down. `-fixed` keeps `-concurrency` in flight at all times.
- A busy or failed request is sent again, up to `-retries` times (12), waiting longer each time and never less than
  the server's `Retry-After`.
- A line the server rejects (422) goes to the errors file with the server's reason, and the run goes on.
- A wrong key or path (401, 403, 404) stops the run at once: nothing useful can follow.
- Ctrl-C finishes the requests in flight and stops. A second Ctrl-C stops at once.
- `-resume` skips the lines already in the results file and the lines rejected for good, so a stopped or killed run
  continues where it was. A results file whose last line was cut by a kill is repaired first.
  `-retry-rejected` sends the rejected lines again too (after fixing the server side).

Exit code: 0 every line answered, 1 some lines are in the errors file, 2 the run could not start or was stopped by
the server (key, path, bad flag), 130 interrupted.

## Sizing `-concurrency`

One VM batches the requests that arrive together, so it works best with several requests waiting. Start near 30
times the number of VMs you expect at the peak and read `concurrency_final` in the summary: if it ended far below
`-concurrency`, the fleet was the limit, not the tool.

## Tests

```bash
go test -race ./...                      # a fake server that fails on purpose: busy, dropped connections, wrong key, cut files
uv run pytest tests/tools                # from the repository root: this tool against the real server with a fake scorer
```

Neither test measures speed against a GPU. The first real number comes from one VM (see
[docs/gcp_runbook.md](../../docs/gcp_runbook.md)).
