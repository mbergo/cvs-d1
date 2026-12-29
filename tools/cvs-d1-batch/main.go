// cvs-d1-batch sends JSONL files of any size to a cvs-d1 server or fleet and writes one result line per input line.
//
//	cvs-d1-batch -url http://FLEET_ADDRESS -out results.jsonl examples-000.jsonl.gz examples-001.jsonl.gz
//	cvs-d1-batch -url http://FLEET_ADDRESS -out results.jsonl -resume examples-*.jsonl.gz     # continue after a stop
//
// The key comes from -key or CVS_D1_API_KEY. Standard library only: `go build` gives one static binary.
//
// Input lines, one JSON object each (.jsonl or .jsonl.gz, "-" for stdin), in either shape:
//
//	{"id": "t1", "state": ..., "questions": {"refund": {"type": "noul", "instructions": "..."}}}   the API request (docs/api.md)
//	{"id": "q1", "state": ..., "question": {"type": "binary", "instruction": "..."}, "target": true}   this repository's data files
//
// A request line is sent as it is to /v1/systemone (only model, state and questions are forwarded). Question lines
// that follow each other with the same state are sent together to /classify, so the state is read once; when they
// carry a `target`, the summary reports the share answered correctly. Send data/eval.jsonl, not data/ova/eval.jsonl:
// the server lists the options in each question itself.
//
// Files are read as a stream: memory use does not grow with the input. Requests run in parallel, up to -concurrency
// at a time; the number in flight starts at -start and grows while the server answers, and is halved when the server
// says it is busy (429, 502, 503, 504, 529) or a request times out, so the tool follows an autoscaling fleet up and
// down instead of drowning it. A busy or failed request is sent again (-retries, with backoff; Retry-After is
// respected). A line the server rejects (422) goes to the errors file and the run goes on. A wrong key or path (401,
// 403, 404) stops the run at once.
//
// Output, all next to -out:
//
//	results.jsonl                one line per answered input line: file, line, id, status, ms, and the response (or the answer)
//	results.jsonl.errors.jsonl   the lines that were not answered, with the reason
//	results.jsonl.summary.json   the numbers: lines and decisions per second, latency percentiles, retries, accuracy
//
// -resume skips every line already in results.jsonl and every line the server rejected for good, so a run that was
// stopped (Ctrl-C finishes the requests in flight first) or killed continues where it was, without sending a line twice.
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Config is everything a run needs. The zero value of the unexported fields is right for real use; tests set them.
type Config struct {
	URL, Key, Model, Path string
	Inputs                []string
	Out, Errors, Summary  string
	Concurrency, Start    int
	Fixed                 bool
	Retries               int
	Timeout               time.Duration
	Resume, RetryFailed   bool
	Limit                 int64
	Group                 int
	Progress              time.Duration

	backoff time.Duration                              // first retry delay (default 500 ms)
	sleep   func(ctx context.Context, d time.Duration) // default: a real sleep that ends early when ctx is done
	client  *http.Client                               // default: built from Concurrency and Timeout
	stdin   io.Reader                                  // default os.Stdin
	drain   <-chan struct{}                            // closed = stop reading input and finish what is in flight
}

// Summary is written to the summary file and returned by run.
type Summary struct {
	Started          string           `json:"started"`
	Finished         string           `json:"finished"`
	ElapsedSeconds   float64          `json:"elapsed_seconds"`
	URL              string           `json:"url"`
	Files            []string         `json:"files"`
	LinesRead        int64            `json:"lines_read"`
	LinesSkipped     int64            `json:"lines_skipped_already_done"`
	LinesOK          int64            `json:"lines_ok"`
	LinesFailed      int64            `json:"lines_failed"`
	LinesRejected    int64            `json:"lines_rejected_by_server"`
	LinesInvalid     int64            `json:"lines_invalid_input"`
	Requests         int64            `json:"requests_ok"`
	Decisions        int64            `json:"decisions"`
	InputTokens      int64            `json:"input_tokens"`
	Retries          int64            `json:"retries"`
	Statuses         map[string]int64 `json:"http_statuses"`
	LinesPerSecond   float64          `json:"lines_per_second"`
	DecisionsPerSec  float64          `json:"decisions_per_second"`
	LatencyMS        map[string]int64 `json:"latency_ms"`
	ConcurrencyMax   int              `json:"concurrency_max"`
	ConcurrencyPeak  int              `json:"concurrency_peak"`
	ConcurrencyFinal int              `json:"concurrency_final"`
	Accuracy         *Accuracy        `json:"accuracy,omitempty"`
	Interrupted      bool             `json:"interrupted"`
	Fatal            string           `json:"fatal,omitempty"`
}

// Accuracy is reported when question lines carry a `target`.
type Accuracy struct {
	Scored  int64               `json:"scored"`
	Correct int64               `json:"correct"`
	Percent float64             `json:"percent"`
	ByType  map[string][2]int64 `json:"by_type_correct_scored"`
}

type lineRef struct {
	file   string
	n      int
	id     string // as JSON (a quoted string or a number), "" when the line has none
	qid    string // question lines: the id sent to the server
	qtype  string
	target json.RawMessage
}

type job struct {
	path      string
	body      []byte
	lines     []lineRef
	decisions int64
	native    bool
}

type outLine struct {
	errors bool
	data   []byte
}

// ---------- the limiter: how many requests may be in flight ----------

type limiter struct {
	mu                   sync.Mutex
	cond                 *sync.Cond
	limit, max, inflight int
	peak, streak         int
	slowStart, fixed     bool
	lastCut              time.Time
	now                  func() time.Time
}

func newLimiter(ctx context.Context, start, max int, fixed bool) *limiter {
	if max < 1 {
		max = 1
	}
	if start < 1 || start > max || fixed {
		start = max
		if !fixed && max > 8 {
			start = 8
		}
	}
	l := &limiter{limit: start, max: max, slowStart: !fixed, fixed: fixed, now: time.Now}
	l.cond = sync.NewCond(&l.mu)
	go func() { <-ctx.Done(); l.mu.Lock(); l.cond.Broadcast(); l.mu.Unlock() }()
	return l
}

func (l *limiter) acquire(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for l.inflight >= l.limit {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		l.cond.Wait()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	l.inflight++
	if l.inflight > l.peak {
		l.peak = l.inflight
	}
	return nil
}

func (l *limiter) release() {
	l.mu.Lock()
	l.inflight--
	l.cond.Broadcast()
	l.mu.Unlock()
}

// ok: an answered request. Slow start adds one slot per answer (doubling per round); after the first cut, one slot per
// full round of answers.
func (l *limiter) ok() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fixed || l.limit >= l.max {
		return
	}
	l.streak++
	if l.slowStart || l.streak >= l.limit {
		l.limit++
		l.streak = 0
		l.cond.Broadcast()
	}
}

// busy: the server said it is overloaded, or did not answer in time. Halve, at most once a second, so a burst of busy
// answers from the same moment counts once.
func (l *limiter) busy() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fixed {
		return
	}
	l.slowStart, l.streak = false, 0
	if t := l.now(); t.Sub(l.lastCut) >= time.Second {
		l.lastCut = t
		if l.limit = l.limit / 2; l.limit < 1 {
			l.limit = 1
		}
	}
}

func (l *limiter) snapshot() (limit, inflight, peak int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.limit, l.inflight, l.peak
}

// ---------- which lines are already done (resume) ----------

type doneSet struct{ files map[string][]uint64 }

func (d *doneSet) add(file string, n int) {
	if n < 0 {
		return
	}
	bits := d.files[file]
	if w := n / 64; w >= len(bits) {
		grown := make([]uint64, w+1+w/4)
		copy(grown, bits)
		bits = grown
	}
	bits[n/64] |= 1 << (n % 64)
	d.files[file] = bits
}

func (d *doneSet) has(file string, n int) bool {
	bits := d.files[file]
	return n >= 0 && n/64 < len(bits) && bits[n/64]&(1<<(n%64)) != 0
}

// fileLine reads the file and line of an output line. Lines written by this tool start with {"file":"...","line":N,
// which is read without parsing the rest (a results file of millions of lines is read in seconds).
func fileLine(b []byte) (file string, n int, ok bool) {
	const p1, p2 = `{"file":`, `,"line":`
	if bytes.HasPrefix(b, []byte(p1)) {
		rest := b[len(p1):]
		if end := closingQuote(rest); end > 0 {
			var f string
			if json.Unmarshal(rest[:end+1], &f) == nil && bytes.HasPrefix(rest[end+1:], []byte(p2)) {
				digits := rest[end+1+len(p2):]
				i := 0
				for i < len(digits) && digits[i] >= '0' && digits[i] <= '9' {
					i++
				}
				if v, err := strconv.Atoi(string(digits[:i])); err == nil && i > 0 {
					return f, v, true
				}
			}
		}
	}
	var v struct {
		File *string `json:"file"`
		Line *int    `json:"line"`
	}
	if json.Unmarshal(b, &v) != nil || v.File == nil || v.Line == nil {
		return "", 0, false
	}
	return *v.File, *v.Line, true
}

func closingQuote(b []byte) int {
	if len(b) == 0 || b[0] != '"' {
		return -1
	}
	for i := 1; i < len(b); i++ {
		switch b[i] {
		case '\\':
			i++
		case '"':
			return i
		}
	}
	return -1
}

// loadDone reads an output file of an earlier run into done. A last line cut short by a kill is removed from the file,
// so the next append starts on a clean line. onlyPermanent: count only lines marked "permanent":true (the errors file).
func loadDone(path string, done *doneSet, onlyPermanent bool) (int64, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)
	var count, good int64
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 && line[len(line)-1] == '\n' {
			good += int64(len(line))
			if file, n, ok := fileLine(bytes.TrimSpace(line)); ok && (!onlyPermanent || bytes.Contains(line, []byte(`"permanent":true`))) {
				if !done.has(file, n) {
					count++
				}
				done.add(file, n)
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return count, err
		}
	}
	return count, f.Truncate(good)
}

// ---------- reading the input ----------

func openInput(path string, stdin io.Reader) (io.Reader, func(), error) {
	if path == "-" {
		return stdin, func() {}, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	if !strings.HasSuffix(path, ".gz") {
		return f, func() { f.Close() }, nil
	}
	z, err := gzip.NewReader(bufio.NewReaderSize(f, 1<<20))
	if err != nil {
		f.Close()
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	return z, func() { z.Close(); f.Close() }, nil
}

func rawID(v json.RawMessage) string {
	v = bytes.TrimSpace(v)
	if len(v) == 0 || bytes.Equal(v, []byte("null")) || v[0] == '{' || v[0] == '[' {
		return ""
	}
	return string(v)
}

type run struct {
	cfg       Config
	lim       *limiter
	out       chan outLine
	jobs      chan job
	fatal     atomic.Pointer[string]
	cancel    context.CancelFunc
	start     time.Time
	read      atomic.Int64
	skipped   atomic.Int64
	linesOK   atomic.Int64
	failed    atomic.Int64
	rejected  atomic.Int64
	invalid   atomic.Int64
	requests  atomic.Int64
	decisions atomic.Int64
	tokens    atomic.Int64
	retries   atomic.Int64
	statusMu  sync.Mutex
	statuses  map[string]int64
	hist      []atomic.Int64 // latency of answered requests, one bucket per millisecond, the last one for anything longer
	latSum    atomic.Int64
	latMax    atomic.Int64
	accMu     sync.Mutex
	acc       map[string][2]int64
}

const histMS = 600000

func (r *run) status(key string) {
	r.statusMu.Lock()
	r.statuses[key]++
	r.statusMu.Unlock()
}

func (r *run) errLine(ref lineRef, status int, msg string, permanent bool) {
	b := lineHead(ref, status)
	b = append(b, `,"error":`...)
	m, _ := json.Marshal(msg)
	b = append(b, m...)
	b = append(b, `,"permanent":`...)
	b = strconv.AppendBool(b, permanent)
	b = append(b, "}\n"...)
	r.out <- outLine{errors: true, data: b}
	r.failed.Add(1)
}

func lineHead(ref lineRef, status int) []byte {
	b := make([]byte, 0, 256)
	b = append(b, `{"file":`...)
	f, _ := json.Marshal(ref.file)
	b = append(b, f...)
	b = append(b, `,"line":`...)
	b = strconv.AppendInt(b, int64(ref.n), 10)
	if ref.id != "" {
		b = append(b, `,"id":`...)
		b = append(b, ref.id...)
	}
	b = append(b, `,"status":`...)
	b = strconv.AppendInt(b, int64(status), 10)
	return b
}

// feed reads every input and sends jobs; it returns when the input ends, the limit is reached or ctx is done.
func (r *run) feed(ctx context.Context, done *doneSet) error {
	defer close(r.jobs)
	var group []lineRef
	var groupQs []json.RawMessage
	var groupState []byte
	flush := func() bool {
		if len(group) == 0 {
			return true
		}
		body, _ := json.Marshal(map[string]any{"state": json.RawMessage(groupState), "questions": groupQs})
		j := job{path: "/classify", body: body, lines: group, decisions: int64(len(group)), native: true}
		group, groupQs, groupState = nil, nil, nil
		select {
		case r.jobs <- j:
			return true
		case <-ctx.Done():
			return false
		}
	}
	for _, path := range r.cfg.Inputs {
		in, closeIn, err := openInput(path, r.cfg.stdin)
		if err != nil {
			return err
		}
		br := bufio.NewReaderSize(in, 1<<20)
		for n := 1; ; n++ {
			line, err := br.ReadBytes('\n')
			if err != nil && err != io.EOF {
				closeIn()
				return fmt.Errorf("%s line %d: %w", path, n, err)
			}
			if trimmed := bytes.TrimSpace(line); len(trimmed) > 0 {
				stop := false
				select {
				case <-r.cfg.drain:
					stop = true
				default:
				}
				if stop || ctx.Err() != nil || (r.cfg.Limit > 0 && r.read.Load() >= r.cfg.Limit) {
					closeIn()
					flush()
					return nil
				}
				if done.has(path, n) {
					r.skipped.Add(1)
				} else {
					r.read.Add(1)
					ref := lineRef{file: path, n: n}
					var obj map[string]json.RawMessage
					switch jerr := json.Unmarshal(trimmed, &obj); {
					case jerr != nil:
						r.invalid.Add(1)
						r.errLine(ref, 0, "not a JSON object: "+jerr.Error(), true)
					case len(obj["questions"]) > 0 && len(obj["state"]) > 0:
						if !flush() {
							closeIn()
							return nil
						}
						ref.id = rawID(obj["id"])
						req := map[string]json.RawMessage{"state": obj["state"], "questions": obj["questions"]}
						if m := obj["model"]; len(m) > 0 {
							req["model"] = m
						} else if r.cfg.Model != "" {
							req["model"], _ = json.Marshal(r.cfg.Model)
						}
						var qs map[string]json.RawMessage
						count := int64(1)
						if json.Unmarshal(obj["questions"], &qs) == nil && len(qs) > 0 {
							count = int64(len(qs))
						}
						body, _ := json.Marshal(req)
						select {
						case r.jobs <- job{path: r.cfg.Path, body: body, lines: []lineRef{ref}, decisions: count}:
						case <-ctx.Done():
							closeIn()
							return nil
						}
					case len(obj["question"]) > 0 && len(obj["state"]) > 0:
						var q map[string]json.RawMessage
						if json.Unmarshal(obj["question"], &q) != nil || q == nil { // `null` unmarshals to a nil map
							r.invalid.Add(1)
							r.errLine(ref, 0, "`question` is not a JSON object", true)
							break
						}
						if len(group) > 0 && (len(group) >= r.cfg.Group || !bytes.Equal(groupState, obj["state"])) {
							if !flush() {
								closeIn()
								return nil
							}
						}
						ref.id, ref.target = rawID(obj["id"]), obj["target"]
						ref.qid = "l" + strconv.Itoa(n) // unique in the group whatever ids the file holds
						json.Unmarshal(q["type"], &ref.qtype)
						q["id"], _ = json.Marshal(ref.qid)
						qb, _ := json.Marshal(q)
						if groupState == nil {
							groupState = append([]byte(nil), obj["state"]...)
						}
						group, groupQs = append(group, ref), append(groupQs, qb)
					default:
						r.invalid.Add(1)
						r.errLine(ref, 0, "the line needs `state` and either `questions` or `question`", true)
					}
				}
			}
			if err == io.EOF {
				break
			}
		}
		closeIn()
		if !flush() {
			return nil
		}
	}
	return nil
}

// ---------- sending ----------

func busyStatus(code int) bool {
	return code == 429 || code == 502 || code == 503 || code == 504 || code == 529
}

func (r *run) work(ctx context.Context, wg *sync.WaitGroup) {
	defer wg.Done()
	for j := range r.jobs {
		r.send(ctx, j)
	}
}

func (r *run) send(ctx context.Context, j job) {
	var lastStatus int
	var lastErr string
	for attempt := 0; ; attempt++ {
		if ctx.Err() != nil {
			for _, ref := range j.lines {
				r.errLine(ref, lastStatus, "stopped before it was answered", false)
			}
			return
		}
		if attempt > r.cfg.Retries {
			for _, ref := range j.lines {
				r.errLine(ref, lastStatus, fmt.Sprintf("gave up after %d attempts: %s", attempt, lastErr), false)
			}
			return
		}
		if r.lim.acquire(ctx) != nil {
			continue
		}
		t0 := time.Now()
		status, body, retryAfter, err := r.post(ctx, j)
		ms := time.Since(t0).Milliseconds()
		r.lim.release()
		switch {
		case err != nil:
			if ctx.Err() != nil {
				continue
			}
			lastStatus, lastErr = 0, err.Error()
			r.status("network")
			r.lim.busy()
		case status == 200:
			r.status("200")
			r.lim.ok()
			r.observe(ms)
			if !r.answered(j, body, ms, attempt+1) {
				lastStatus, lastErr = 200, "the response held no answer for a question"
				break
			}
			return
		case status == 401 || status == 403 || status == 404:
			r.status(strconv.Itoa(status))
			msg := fmt.Sprintf("HTTP %d from %s%s: %s (wrong key, URL or model: the run stops)", status, r.cfg.URL, j.path, apiMessage(body))
			if r.fatal.CompareAndSwap(nil, &msg) {
				r.cancel()
			}
			for _, ref := range j.lines {
				r.errLine(ref, status, apiMessage(body), false)
			}
			return
		case busyStatus(status) || status == 408 || status >= 500:
			r.status(strconv.Itoa(status))
			lastStatus, lastErr = status, apiMessage(body)
			if busyStatus(status) {
				r.lim.busy()
			}
		default: // 4xx: the server understood and refused; sending it again gives the same answer
			r.status(strconv.Itoa(status))
			for _, ref := range j.lines {
				r.rejected.Add(1)
				r.errLine(ref, status, apiMessage(body), true)
			}
			return
		}
		r.retries.Add(1)
		delay := r.cfg.backoff << min(attempt, 6)
		if delay > 30*time.Second {
			delay = 30 * time.Second
		}
		delay = delay/2 + time.Duration(rand.Int63n(int64(delay)/2+1))
		if retryAfter > delay {
			delay = retryAfter
		}
		r.cfg.sleep(ctx, delay)
	}
}

func (r *run) post(ctx context.Context, j job) (int, []byte, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.cfg.URL+j.path, bytes.NewReader(j.body))
	if err != nil {
		return 0, nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if r.cfg.Key != "" {
		req.Header.Set("Authorization", "Bearer "+r.cfg.Key)
	}
	resp, err := r.cfg.client.Do(req)
	if err != nil {
		return 0, nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return 0, nil, 0, err
	}
	var after time.Duration
	if s, err := strconv.ParseFloat(resp.Header.Get("Retry-After"), 64); err == nil && s > 0 {
		after = time.Duration(math.Min(s, 300) * float64(time.Second))
	}
	return resp.StatusCode, body, after, nil
}

func apiMessage(body []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
			Param   string `json:"param"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &e) == nil && e.Error.Message != "" {
		if e.Error.Param != "" {
			return e.Error.Message + " (" + e.Error.Param + ")"
		}
		return e.Error.Message
	}
	if s := strings.TrimSpace(string(body)); len(s) > 300 {
		return s[:300]
	} else {
		return s
	}
}

func (r *run) observe(ms int64) {
	r.latSum.Add(ms)
	for {
		old := r.latMax.Load()
		if ms <= old || r.latMax.CompareAndSwap(old, ms) {
			break
		}
	}
	if ms < 0 {
		ms = 0
	}
	if ms > histMS {
		ms = histMS
	}
	r.hist[ms].Add(1)
}

// answered writes the result lines of an answered job; false when the response is not usable (the job is sent again).
func (r *run) answered(j job, body []byte, ms int64, attempts int) bool {
	tail := func(b []byte) []byte {
		b = append(b, `,"ms":`...)
		b = strconv.AppendInt(b, ms, 10)
		if attempts > 1 {
			b = append(b, `,"attempts":`...)
			b = strconv.AppendInt(b, int64(attempts), 10)
		}
		return b
	}
	if !j.native {
		if !json.Valid(body) {
			return false
		}
		var u struct {
			Usage struct {
				InputTokens int64 `json:"input_tokens"`
			} `json:"usage"`
		}
		json.Unmarshal(body, &u)
		b := tail(lineHead(j.lines[0], 200))
		b = append(b, `,"response":`...)
		var compact bytes.Buffer
		json.Compact(&compact, body)
		b = append(b, compact.Bytes()...)
		b = append(b, "}\n"...)
		r.out <- outLine{data: b}
		r.finish(1, j.decisions, u.Usage.InputTokens)
		return true
	}
	var resp struct {
		Questions []json.RawMessage `json:"questions"`
		Meta      struct {
			InputTokens int64 `json:"input_tokens"`
		} `json:"meta"`
	}
	if json.Unmarshal(body, &resp) != nil {
		return false
	}
	byID := make(map[string]json.RawMessage, len(resp.Questions))
	for _, q := range resp.Questions {
		var h struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(q, &h) == nil {
			byID[h.ID] = q
		}
	}
	for _, ref := range j.lines {
		if _, ok := byID[ref.qid]; !ok {
			return false
		}
	}
	for _, ref := range j.lines {
		ans := byID[ref.qid]
		b := tail(lineHead(ref, 200))
		b = append(b, `,"answer":`...)
		var compact bytes.Buffer
		json.Compact(&compact, ans)
		b = append(b, compact.Bytes()...)
		if t := bytes.TrimSpace(ref.target); len(t) > 0 {
			var a struct {
				Selected json.RawMessage `json:"selected"`
			}
			json.Unmarshal(ans, &a)
			correct := sameAnswer(a.Selected, t)
			b = append(b, `,"target":`...)
			b = append(b, t...)
			b = append(b, `,"correct":`...)
			b = strconv.AppendBool(b, correct)
			r.accMu.Lock()
			v := r.acc[ref.qtype]
			if correct {
				v[0]++
			}
			v[1]++
			r.acc[ref.qtype] = v
			r.accMu.Unlock()
		}
		b = append(b, "}\n"...)
		r.out <- outLine{data: b}
	}
	r.finish(int64(len(j.lines)), j.decisions, resp.Meta.InputTokens)
	return true
}

func (r *run) finish(lines, decisions, tokens int64) {
	r.requests.Add(1)
	r.linesOK.Add(lines)
	r.decisions.Add(decisions)
	r.tokens.Add(tokens)
}

// sameAnswer: the selected value equals the target. A list is compared as a set (multilabel).
func sameAnswer(selected, target json.RawMessage) bool {
	var a, b any
	if json.Unmarshal(selected, &a) != nil || json.Unmarshal(target, &b) != nil {
		return false
	}
	la, okA := a.([]any)
	lb, okB := b.([]any)
	if okA != okB {
		return false
	}
	if !okA {
		return a != nil && a == b
	}
	set := func(l []any) []string {
		seen := map[string]bool{}
		for _, v := range l {
			seen[fmt.Sprint(v)] = true
		}
		out := make([]string, 0, len(seen))
		for k := range seen {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	sa, sb := set(la), set(lb)
	if len(sa) != len(sb) {
		return false
	}
	for i := range sa {
		if sa[i] != sb[i] {
			return false
		}
	}
	return true
}

// ---------- the run ----------

func (r *run) percentile(total int64, p float64) int64 {
	if total == 0 {
		return 0
	}
	want := int64(math.Ceil(p * float64(total)))
	var seen int64
	for ms := range r.hist {
		if seen += r.hist[ms].Load(); seen >= want {
			return int64(ms)
		}
	}
	return histMS
}

func (r *run) latency() map[string]int64 {
	var total int64
	for i := range r.hist {
		total += r.hist[i].Load()
	}
	out := map[string]int64{"p50": r.percentile(total, 0.50), "p90": r.percentile(total, 0.90), "p95": r.percentile(total, 0.95),
		"p99": r.percentile(total, 0.99), "max": r.latMax.Load(), "mean": 0}
	if total > 0 {
		out["mean"] = r.latSum.Load() / total
	}
	return out
}

func (r *run) progress(w io.Writer) {
	el := time.Since(r.start).Seconds()
	limit, inflight, _ := r.lim.snapshot()
	lat := r.latency()
	fmt.Fprintf(w, "%s  lines ok %d  failed %d  skipped %d | %.0f lines/s  %.0f decisions/s | p50 %d ms  p95 %d ms | in flight %d of %d (max %d) | retries %d\n",
		time.Now().Format("15:04:05"), r.linesOK.Load(), r.failed.Load(), r.skipped.Load(), float64(r.linesOK.Load())/el,
		float64(r.decisions.Load())/el, lat["p50"], lat["p95"], inflight, limit, r.cfg.Concurrency, r.retries.Load())
}

// Run does one whole run. The exit code: 0 every line answered, 1 some lines were not, 2 the run could not start or
// was stopped by the server (wrong key, URL or model), 130 interrupted.
func Run(ctx context.Context, cfg Config, stderr io.Writer) (Summary, int) {
	fail := func(msg string) (Summary, int) {
		fmt.Fprintln(stderr, "cvs-d1-batch:", msg)
		return Summary{Fatal: msg}, 2
	}
	cfg.URL = strings.TrimRight(cfg.URL, "/")
	switch {
	case cfg.URL == "":
		return fail("-url is required (the address of the server or of the fleet's load balancer)")
	case !strings.HasPrefix(cfg.URL, "http://") && !strings.HasPrefix(cfg.URL, "https://"):
		return fail("-url must start with http:// or https://")
	case cfg.Out == "":
		return fail("-out is required (the results file)")
	case len(cfg.Inputs) == 0:
		return fail("give one or more input files (.jsonl or .jsonl.gz, or - for stdin)")
	}
	if cfg.Concurrency < 1 {
		cfg.Concurrency = 64
	}
	if cfg.Group < 1 {
		cfg.Group = 64
	}
	if cfg.Retries < 0 {
		cfg.Retries = 0
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 300 * time.Second
	}
	if cfg.Path == "" {
		cfg.Path = "/v1/systemone"
	}
	if cfg.Errors == "" {
		cfg.Errors = cfg.Out + ".errors.jsonl"
	}
	if cfg.Summary == "" {
		cfg.Summary = cfg.Out + ".summary.json"
	}
	if cfg.backoff <= 0 {
		cfg.backoff = 500 * time.Millisecond
	}
	if cfg.sleep == nil {
		cfg.sleep = func(ctx context.Context, d time.Duration) {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-t.C:
			case <-ctx.Done():
			}
		}
	}
	if cfg.client == nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.MaxIdleConns, tr.MaxIdleConnsPerHost, tr.MaxConnsPerHost = cfg.Concurrency, cfg.Concurrency, 0
		cfg.client = &http.Client{Transport: tr, Timeout: cfg.Timeout}
	}
	if cfg.stdin == nil {
		cfg.stdin = os.Stdin
	}
	seen := map[string]bool{}
	for _, p := range cfg.Inputs {
		if seen[p] {
			return fail("the input file " + p + " is listed twice")
		}
		seen[p] = true
		if p != "-" {
			if _, err := os.Stat(p); err != nil {
				return fail(err.Error())
			}
		}
	}

	done := &doneSet{files: map[string][]uint64{}}
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if cfg.Resume {
		n, err := loadDone(cfg.Out, done, false)
		if err != nil {
			return fail("reading " + cfg.Out + ": " + err.Error())
		}
		var rejected int64
		if !cfg.RetryFailed {
			if rejected, err = loadDone(cfg.Errors, done, true); err != nil {
				return fail("reading " + cfg.Errors + ": " + err.Error())
			}
		}
		fmt.Fprintf(stderr, "resume: %d lines already answered, %d rejected for good; they are skipped\n", n, rejected)
	} else if st, err := os.Stat(cfg.Out); err == nil && st.Size() > 0 {
		return fail(cfg.Out + " exists and is not empty: add -resume to continue it, or choose another -out")
	} else {
		flags |= os.O_TRUNC
	}
	outF, err := os.OpenFile(cfg.Out, flags, 0o644)
	if err != nil {
		return fail(err.Error())
	}
	errF, err := os.OpenFile(cfg.Errors, flags, 0o644)
	if err != nil {
		outF.Close()
		return fail(err.Error())
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r := &run{cfg: cfg, cancel: cancel, start: time.Now(), statuses: map[string]int64{}, acc: map[string][2]int64{},
		hist: make([]atomic.Int64, histMS+1), out: make(chan outLine, 4096), jobs: make(chan job, 2*cfg.Concurrency)}
	r.lim = newLimiter(ctx, cfg.Start, cfg.Concurrency, cfg.Fixed)

	var writerErr error
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		ow, ew := bufio.NewWriterSize(outF, 1<<20), bufio.NewWriterSize(errF, 1<<16)
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		keep := func(err error) {
			if err != nil && writerErr == nil {
				writerErr = err
				msg := "cannot write the results: " + err.Error()
				if r.fatal.CompareAndSwap(nil, &msg) {
					cancel()
				}
			}
		}
		for {
			select {
			case l, ok := <-r.out:
				if !ok {
					keep(ow.Flush())
					keep(ew.Flush())
					keep(outF.Sync())
					keep(outF.Close())
					keep(errF.Close())
					return
				}
				if l.errors {
					_, err := ew.Write(l.data)
					keep(err)
				} else {
					_, err := ow.Write(l.data)
					keep(err)
				}
			case <-tick.C:
				keep(ow.Flush())
				keep(ew.Flush())
			}
		}
	}()

	stopProgress := make(chan struct{})
	if cfg.Progress > 0 {
		go func() {
			t := time.NewTicker(cfg.Progress)
			defer t.Stop()
			for {
				select {
				case <-t.C:
					r.progress(stderr)
				case <-stopProgress:
					return
				}
			}
		}()
	}

	var wg sync.WaitGroup
	for i := 0; i < cfg.Concurrency; i++ {
		wg.Add(1)
		go r.work(ctx, &wg)
	}
	feedErr := r.feed(ctx, done)
	wg.Wait()
	close(stopProgress)
	close(r.out)
	<-writerDone

	drained := false
	select {
	case <-cfg.drain:
		drained = true
	default:
	}
	limit, _, peak := r.lim.snapshot()
	el := time.Since(r.start).Seconds()
	s := Summary{Started: r.start.UTC().Format(time.RFC3339), Finished: time.Now().UTC().Format(time.RFC3339), ElapsedSeconds: math.Round(el*1000) / 1000,
		URL: cfg.URL, Files: cfg.Inputs, LinesRead: r.read.Load(), LinesSkipped: r.skipped.Load(), LinesOK: r.linesOK.Load(),
		LinesFailed: r.failed.Load(), LinesRejected: r.rejected.Load(), LinesInvalid: r.invalid.Load(), Requests: r.requests.Load(),
		Decisions: r.decisions.Load(), InputTokens: r.tokens.Load(), Retries: r.retries.Load(), Statuses: r.statuses, LatencyMS: r.latency(),
		ConcurrencyMax: cfg.Concurrency, ConcurrencyPeak: peak, ConcurrencyFinal: limit}
	if el > 0 {
		s.LinesPerSecond = math.Round(float64(s.LinesOK)/el*100) / 100
		s.DecisionsPerSec = math.Round(float64(s.Decisions)/el*100) / 100
	}
	if len(r.acc) > 0 {
		a := &Accuracy{ByType: r.acc}
		for _, v := range r.acc {
			a.Correct += v[0]
			a.Scored += v[1]
		}
		a.Percent = math.Round(float64(a.Correct)/float64(a.Scored)*10000) / 100
		s.Accuracy = a
	}
	code := 0
	if s.LinesFailed > 0 {
		code = 1
	}
	if f := r.fatal.Load(); f != nil {
		s.Fatal, code = *f, 2
	} else if feedErr != nil {
		s.Fatal, code = feedErr.Error(), 2
	} else if drained || ctx.Err() != nil {
		s.Interrupted, code = true, 130
	}
	if b, err := json.MarshalIndent(s, "", "  "); err == nil {
		if err := os.WriteFile(cfg.Summary, append(b, '\n'), 0o644); err != nil && s.Fatal == "" {
			s.Fatal, code = "cannot write the summary: "+err.Error(), 2
		}
	}
	lat := s.LatencyMS
	fmt.Fprintf(stderr, "done in %.1f s: %d lines answered, %d not (%d rejected by the server, %d invalid input), %d skipped | %.1f lines/s, %.1f decisions/s | p50 %d ms, p95 %d ms, p99 %d ms | %d retries\n",
		el, s.LinesOK, s.LinesFailed, s.LinesRejected, s.LinesInvalid, s.LinesSkipped, s.LinesPerSecond, s.DecisionsPerSec, lat["p50"], lat["p95"], lat["p99"], s.Retries)
	if s.Accuracy != nil {
		fmt.Fprintf(stderr, "accuracy: %d of %d correct (%.2f%%)\n", s.Accuracy.Correct, s.Accuracy.Scored, s.Accuracy.Percent)
	}
	if s.Fatal != "" {
		fmt.Fprintln(stderr, "STOPPED:", s.Fatal)
	} else if s.Interrupted {
		fmt.Fprintln(stderr, "interrupted: run the same command with -resume to continue")
	} else if s.LinesFailed > s.LinesRejected+s.LinesInvalid {
		fmt.Fprintln(stderr, "some lines were not answered: run the same command with -resume to send them again; reasons are in", cfg.Errors)
	}
	return s, code
}

func main() {
	var cfg Config
	fs := flag.NewFlagSet("cvs-d1-batch", flag.ExitOnError)
	fs.StringVar(&cfg.URL, "url", os.Getenv("CVS_D1_URL"), "address of the server or of the fleet's load balancer, e.g. http://34.1.2.3 (or CVS_D1_URL)")
	fs.StringVar(&cfg.Key, "key", "", "API key (default: CVS_D1_API_KEY; prefer the variable, a flag shows in the process list)")
	fs.StringVar(&cfg.Out, "out", "", "results file (JSONL); the errors and summary files are written next to it")
	fs.StringVar(&cfg.Errors, "errors", "", "errors file (default: OUT.errors.jsonl)")
	fs.StringVar(&cfg.Summary, "summary", "", "summary file (default: OUT.summary.json)")
	fs.StringVar(&cfg.Model, "model", "", "model for request lines that name none (default: the server's default)")
	fs.StringVar(&cfg.Path, "path", "/v1/systemone", "route for request lines")
	fs.IntVar(&cfg.Concurrency, "concurrency", 64, "most requests in flight at once; set it near 30 times the number of VMs you expect at the peak")
	fs.IntVar(&cfg.Start, "start", 8, "requests in flight at the start; it grows from here while the server answers")
	fs.BoolVar(&cfg.Fixed, "fixed", false, "always keep -concurrency requests in flight (no adapting to busy answers)")
	fs.IntVar(&cfg.Retries, "retries", 12, "times a busy or failed request is sent again before its lines go to the errors file")
	fs.DurationVar(&cfg.Timeout, "timeout", 300*time.Second, "time allowed for one request")
	fs.BoolVar(&cfg.Resume, "resume", false, "continue an earlier run: skip the lines already in OUT and those rejected for good")
	fs.BoolVar(&cfg.RetryFailed, "retry-rejected", false, "with -resume: send the lines the server rejected again too")
	fs.Int64Var(&cfg.Limit, "limit", 0, "stop after this many lines (0 = all); for a first try")
	fs.IntVar(&cfg.Group, "group", 64, "question lines with the same state sent in one request, at most (the server takes 64)")
	fs.DurationVar(&cfg.Progress, "progress", 5*time.Second, "how often a progress line is printed (0 = never)")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "usage: cvs-d1-batch -url URL -out RESULTS.jsonl [flags] FILE.jsonl[.gz] ...")
		fs.PrintDefaults()
	}
	fs.Parse(os.Args[1:])
	cfg.Inputs = fs.Args()
	if cfg.Key == "" {
		cfg.Key = os.Getenv("CVS_D1_API_KEY")
	}
	drain := make(chan struct{})
	cfg.drain = drain
	ctx, cancel := context.WithCancel(context.Background())
	sig := make(chan os.Signal, 2)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		fmt.Fprintln(os.Stderr, "\nstopping: finishing the requests in flight (Ctrl-C again to stop now)")
		close(drain)
		<-sig
		cancel()
	}()
	_, code := Run(ctx, cfg, os.Stderr)
	os.Exit(code)
}
