package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ---------- helpers ----------

// server is a fake cvs-d1: it answers /v1/systemone and /classify like the real one, counts what it received per
// input id, tracks how many requests are in flight, and runs `before` first (to fail on purpose).
type server struct {
	*httptest.Server
	mu       sync.Mutex
	seen     map[string]int // answered with 200, by the id inside the state ("s<file>-<line>")
	requests atomic.Int64
	inflight atomic.Int64
	peak     atomic.Int64
	sizes    []int // questions per /classify request
	bodies   [][]byte
	auth     []string
	before   func(w http.ResponseWriter, r *http.Request, n int64) bool // true = it wrote the response itself
	delay    atomic.Int64                                               // nanoseconds each request takes; atomic: a test changes it while cut requests still run
}

func newServer(t *testing.T) *server {
	s := &server{seen: map[string]int{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := s.requests.Add(1)
		cur := s.inflight.Add(1)
		defer s.inflight.Add(-1)
		for {
			p := s.peak.Load()
			if cur <= p || s.peak.CompareAndSwap(p, cur) {
				break
			}
		}
		body, _ := io.ReadAll(r.Body)
		if d := time.Duration(s.delay.Load()); d > 0 {
			time.Sleep(d)
		}
		if s.before != nil && s.before(w, r, n) {
			return
		}
		var req struct {
			State     json.RawMessage `json:"state"`
			Questions json.RawMessage `json:"questions"`
		}
		if json.Unmarshal(body, &req) != nil || len(req.State) == 0 {
			http.Error(w, `{"error":{"type":"invalid_request_error","message":"bad body"}}`, 422)
			return
		}
		var state string
		json.Unmarshal(req.State, &state)
		s.mu.Lock()
		s.seen[state]++
		s.bodies = append(s.bodies, body)
		s.auth = append(s.auth, r.Header.Get("Authorization"))
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/classify" {
			var qs []map[string]json.RawMessage
			json.Unmarshal(req.Questions, &qs)
			s.mu.Lock()
			s.sizes = append(s.sizes, len(qs))
			s.mu.Unlock()
			out := []map[string]any{}
			for _, q := range qs {
				var id, typ, instr string
				json.Unmarshal(q["id"], &id)
				json.Unmarshal(q["type"], &typ)
				json.Unmarshal(q["instruction"], &instr)
				var sel any // the instruction says what the fake model selects
				json.Unmarshal([]byte(instr), &sel)
				out = append(out, map[string]any{"id": id, "type": typ, "selected": sel})
			}
			json.NewEncoder(w).Encode(map[string]any{"questions": out, "meta": map[string]any{"input_tokens": 7 * len(qs)}})
			return
		}
		var qs map[string]json.RawMessage
		json.Unmarshal(req.Questions, &qs)
		answers := map[string]any{}
		for k := range qs {
			answers[k] = map[string]any{"type": "noul", "noul": 0.9}
		}
		json.NewEncoder(w).Encode(map[string]any{"id": "dec_x", "model": "cvs-d1-4b", "answers": answers, "usage": map[string]any{"input_tokens": 11}})
	}))
	t.Cleanup(s.Close)
	return s
}

func apiError(w http.ResponseWriter, status int, typ, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	fmt.Fprintf(w, `{"error":{"type":%q,"message":%q}}`, typ, msg)
}

// requestLines writes n request lines to path (gzip when it ends in .gz); the state of line i is "s<tag>-<i>".
func requestLines(t *testing.T, path, tag string, n int, extra ...string) {
	t.Helper()
	var b bytes.Buffer
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, `{"id":"%s-%d","state":"s%s-%d","questions":{"a":{"type":"noul","instructions":"x"},"b":{"type":"noul","instructions":"y"}}}`+"\n", tag, i, tag, i)
	}
	for _, e := range extra {
		b.WriteString(e)
	}
	write(t, path, b.Bytes())
}

func write(t *testing.T, path string, data []byte) {
	t.Helper()
	if strings.HasSuffix(path, ".gz") {
		var z bytes.Buffer
		w := gzip.NewWriter(&z)
		w.Write(data)
		w.Close()
		data = z.Bytes()
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

type row struct {
	File      string          `json:"file"`
	Line      int             `json:"line"`
	ID        json.RawMessage `json:"id"`
	Status    int             `json:"status"`
	Response  json.RawMessage `json:"response"`
	Answer    json.RawMessage `json:"answer"`
	Target    json.RawMessage `json:"target"`
	Correct   *bool           `json:"correct"`
	Error     string          `json:"error"`
	Permanent bool            `json:"permanent"`
	Attempts  int             `json:"attempts"`
}

// rows reads an output file; every line must be valid JSON ending in a newline.
func rows(t *testing.T, path string) []row {
	t.Helper()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		t.Fatalf("%s does not end with a newline", path)
	}
	var out []row
	for i, l := range bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n")) {
		if len(data) == 0 {
			break
		}
		var r row
		if err := json.Unmarshal(l, &r); err != nil {
			t.Fatalf("%s line %d is not JSON: %v: %.80s", path, i+1, err, l)
		}
		out = append(out, r)
	}
	return out
}

// once fails unless the rows hold each of file:1..n exactly once.
func once(t *testing.T, rs []row, want map[string]int) {
	t.Helper()
	got := map[string]int{}
	for _, r := range rs {
		got[fmt.Sprintf("%s:%d", r.File, r.Line)]++
	}
	total := 0
	for file, n := range want {
		total += n
		for i := 1; i <= n; i++ {
			if c := got[fmt.Sprintf("%s:%d", file, i)]; c != 1 {
				t.Fatalf("%s line %d is in the results %d times, want once", file, i, c)
			}
		}
	}
	if len(rs) != total {
		t.Fatalf("%d result lines, want %d", len(rs), total)
	}
}

func cfgFor(s *server, out string, inputs ...string) Config {
	return Config{URL: s.URL, Key: "sj-test", Out: out, Inputs: inputs, Concurrency: 16, Retries: 12, backoff: time.Millisecond,
		Timeout: 10 * time.Second}
}

func mustRun(t *testing.T, cfg Config, wantCode int) Summary {
	t.Helper()
	var log bytes.Buffer
	s, code := Run(context.Background(), cfg, &log)
	if code != wantCode {
		t.Fatalf("exit code %d, want %d\n%s", code, wantCode, log.String())
	}
	return s
}

// ---------- the run ----------

func TestEveryLineIsAnsweredOnce(t *testing.T) {
	s, dir := newServer(t), t.TempDir()
	a, b, out := filepath.Join(dir, "a.jsonl"), filepath.Join(dir, "b.jsonl.gz"), filepath.Join(dir, "out.jsonl")
	requestLines(t, a, "a", 300, "\n   \n") // blank lines at the end are not lines to answer
	requestLines(t, b, "b", 200)
	cfg := cfgFor(s, out, a, b)
	cfg.Model = "cvs-d1-4b"
	sum := mustRun(t, cfg, 0)

	rs := rows(t, out)
	once(t, rs, map[string]int{a: 300, b: 200})
	for _, r := range rs {
		if r.Status != 200 || !bytes.Contains(r.Response, []byte(`"answers"`)) || len(r.ID) == 0 {
			t.Fatalf("bad result line: %+v", r)
		}
	}
	if len(rows(t, out+".errors.jsonl")) != 0 {
		t.Fatal("errors file should be empty")
	}
	if sum.LinesOK != 500 || sum.LinesRead != 500 || sum.LinesFailed != 0 || sum.Requests != 500 || sum.Decisions != 1000 ||
		sum.InputTokens != 5500 || sum.Statuses["200"] != 500 || sum.LinesPerSecond <= 0 || sum.LatencyMS["p50"] < 0 || sum.Interrupted {
		t.Fatalf("summary: %+v", sum)
	}
	var onDisk Summary
	data, _ := os.ReadFile(out + ".summary.json")
	if json.Unmarshal(data, &onDisk) != nil || onDisk.LinesOK != 500 || onDisk.Decisions != 1000 {
		t.Fatalf("summary file: %s", data)
	}
	if got := s.peak.Load(); got > 16 {
		t.Fatalf("%d requests in flight, more than -concurrency 16", got)
	}
	for i, body := range s.bodies {
		var m map[string]json.RawMessage
		json.Unmarshal(body, &m)
		if len(m) != 3 || string(m["model"]) != `"cvs-d1-4b"` || m["state"] == nil || m["questions"] == nil {
			t.Fatalf("forwarded body should hold model, state and questions only: %s", body)
		}
		if s.auth[i] != "Bearer sj-test" {
			t.Fatalf("Authorization header: %q", s.auth[i])
		}
	}
	for state, n := range s.seen {
		if n != 1 {
			t.Fatalf("the server answered %s %d times", state, n)
		}
	}
}

func TestABusyFleetIsRetriedAndNoLineIsLost(t *testing.T) {
	s, dir := newServer(t), t.TempDir()
	in, out := filepath.Join(dir, "in.jsonl"), filepath.Join(dir, "out.jsonl")
	requestLines(t, in, "x", 3000)
	rng, mu := rand.New(rand.NewSource(7)), sync.Mutex{}
	s.before = func(w http.ResponseWriter, r *http.Request, n int64) bool { // 3 attempts in 10 fail, in every way a fleet fails
		mu.Lock()
		p := rng.Intn(100)
		mu.Unlock()
		switch {
		case p < 6:
			apiError(w, 529, "overloaded_error", "server busy")
		case p < 12:
			w.WriteHeader(503)
			io.WriteString(w, "no healthy upstream")
		case p < 16:
			w.WriteHeader(502)
		case p < 20:
			w.Header().Set("Retry-After", "0")
			apiError(w, 429, "rate_limit_error", "slow down")
		case p < 24:
			apiError(w, 500, "api_error", "internal error")
		case p < 30: // the connection drops with no answer
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
		default:
			return false
		}
		return true
	}
	cfg := cfgFor(s, out, in)
	cfg.Concurrency, cfg.Retries = 32, 40
	sum := mustRun(t, cfg, 0)
	once(t, rows(t, out), map[string]int{in: 3000})
	if n := len(rows(t, out+".errors.jsonl")); n != 0 {
		t.Fatalf("%d lines in the errors file, want none", n)
	}
	if sum.Retries == 0 || sum.Statuses["529"] == 0 || sum.Statuses["503"] == 0 || sum.Statuses["network"] == 0 || sum.LinesOK != 3000 {
		t.Fatalf("summary: %+v", sum)
	}
	for state, n := range s.seen {
		if n != 1 {
			t.Fatalf("the server answered %s %d times: a line was sent again after it had been answered", state, n)
		}
	}
	if got := s.peak.Load(); got > 32 {
		t.Fatalf("%d requests in flight, more than -concurrency 32", got)
	}
}

func TestRetryAfterIsRespected(t *testing.T) {
	s, dir := newServer(t), t.TempDir()
	in, out := filepath.Join(dir, "in.jsonl"), filepath.Join(dir, "out.jsonl")
	requestLines(t, in, "x", 1)
	s.before = func(w http.ResponseWriter, r *http.Request, n int64) bool {
		if n > 2 {
			return false
		}
		w.Header().Set("Retry-After", "7")
		apiError(w, 529, "overloaded_error", "busy")
		return true
	}
	var slept []time.Duration
	cfg := cfgFor(s, out, in)
	cfg.sleep = func(ctx context.Context, d time.Duration) { slept = append(slept, d) }
	mustRun(t, cfg, 0)
	if len(slept) != 2 || slept[0] != 7*time.Second || slept[1] != 7*time.Second {
		t.Fatalf("waited %v between attempts, want 7s twice (the server's Retry-After)", slept)
	}
	if r := rows(t, out); len(r) != 1 || r[0].Attempts != 3 {
		t.Fatalf("result: %+v", r)
	}
}

func TestBackoffGrowsAndStaysUnderHalfAMinute(t *testing.T) {
	s, dir := newServer(t), t.TempDir()
	in, out := filepath.Join(dir, "in.jsonl"), filepath.Join(dir, "out.jsonl")
	requestLines(t, in, "x", 1)
	s.before = func(w http.ResponseWriter, r *http.Request, n int64) bool { w.WriteHeader(503); return true }
	var slept []time.Duration
	cfg := cfgFor(s, out, in)
	cfg.backoff, cfg.Retries = 500*time.Millisecond, 12
	cfg.sleep = func(ctx context.Context, d time.Duration) { slept = append(slept, d) }
	mustRun(t, cfg, 1)
	if len(slept) != 13 {
		t.Fatalf("%d waits, want 13 (one after each of the 13 attempts)", len(slept))
	}
	for i, d := range slept {
		full := 500 * time.Millisecond << min(i, 6)
		if full > 30*time.Second {
			full = 30 * time.Second
		}
		if d < full/2 || d > full {
			t.Fatalf("wait %d was %v, want between %v and %v", i, d, full/2, full)
		}
	}
}

func TestARejectedLineGoesToTheErrorsFileAndTheRunGoesOn(t *testing.T) {
	s, dir := newServer(t), t.TempDir()
	in, out := filepath.Join(dir, "in.jsonl"), filepath.Join(dir, "out.jsonl")
	requestLines(t, in, "x", 100)
	reject := true
	s.before = func(w http.ResponseWriter, r *http.Request, n int64) bool {
		body, _ := io.ReadAll(r.Body)
		_ = body
		return false
	}
	s.Config.Handler = rejecting(s.Config.Handler, func(state string) bool { return reject && strings.HasSuffix(state, "0") })
	sum := mustRun(t, cfgFor(s, out, in), 1)
	bad := rows(t, out+".errors.jsonl")
	if len(bad) != 10 || sum.LinesRejected != 10 || sum.LinesOK != 90 || sum.Retries != 0 {
		t.Fatalf("%d error lines; summary %+v", len(bad), sum)
	}
	for _, r := range bad {
		if r.Status != 422 || !r.Permanent || r.Line%10 != 0 || !strings.Contains(r.Error, "too many options") || !strings.Contains(r.Error, "questions.a") {
			t.Fatalf("error line: %+v", r)
		}
	}
	before := s.requests.Load()
	cfg := cfgFor(s, out, in)
	cfg.Resume = true
	sum = mustRun(t, cfg, 0) // nothing left to send: answered and rejected lines are both skipped
	if s.requests.Load() != before || sum.LinesSkipped != 100 || sum.LinesRead != 0 {
		t.Fatalf("resume sent %d requests; summary %+v", s.requests.Load()-before, sum)
	}
	reject = false
	cfg.RetryFailed = true
	sum = mustRun(t, cfg, 0) // the input was fixed on the server side: -retry-rejected sends those 10 again
	if sum.LinesOK != 10 || sum.LinesSkipped != 90 {
		t.Fatalf("retry-rejected: %+v", sum)
	}
	once(t, rows(t, out), map[string]int{in: 100})
}

// rejecting wraps a handler: requests whose state matches get the server's 422.
func rejecting(next http.Handler, match func(state string) bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			State string `json:"state"`
		}
		json.Unmarshal(body, &req)
		if match(req.State) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(422)
			io.WriteString(w, `{"error":{"type":"invalid_request_error","message":"too many options","param":"questions.a"}}`)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		next.ServeHTTP(w, r)
	})
}

func TestAWrongKeyStopsTheRunAtOnce(t *testing.T) {
	for _, status := range []int{401, 403, 404} {
		s, dir := newServer(t), t.TempDir()
		in, out := filepath.Join(dir, "in.jsonl"), filepath.Join(dir, "out.jsonl")
		requestLines(t, in, "x", 5000)
		s.before = func(w http.ResponseWriter, r *http.Request, n int64) bool {
			apiError(w, status, "authentication_error", "missing or unknown API key")
			return true
		}
		sum := mustRun(t, cfgFor(s, out, in), 2)
		if !strings.Contains(sum.Fatal, fmt.Sprint(status)) || !strings.Contains(sum.Fatal, "missing or unknown API key") {
			t.Fatalf("fatal message: %q", sum.Fatal)
		}
		if n := s.requests.Load(); n > 200 {
			t.Fatalf("status %d: %d requests were sent with a key the server refuses, want the run to stop at once", status, n)
		}
		if len(rows(t, out)) != 0 {
			t.Fatal("no line was answered, the results file must be empty")
		}
		for _, r := range rows(t, out+".errors.jsonl") {
			if r.Permanent {
				t.Fatalf("a line refused for the key must be sent again by -resume: %+v", r)
			}
		}
	}
}

func TestALineThatNeverGetsThroughIsReportedAndResumed(t *testing.T) {
	s, dir := newServer(t), t.TempDir()
	in, out := filepath.Join(dir, "in.jsonl"), filepath.Join(dir, "out.jsonl")
	requestLines(t, in, "x", 20)
	down := true
	s.before = func(w http.ResponseWriter, r *http.Request, n int64) bool {
		if down {
			w.WriteHeader(503)
		}
		return down
	}
	cfg := cfgFor(s, out, in)
	cfg.Retries = 3
	sum := mustRun(t, cfg, 1)
	bad := rows(t, out+".errors.jsonl")
	if len(bad) != 20 || sum.LinesOK != 0 || s.requests.Load() != 80 {
		t.Fatalf("%d error lines, %d requests (want 20 lines x 4 attempts); summary %+v", len(bad), s.requests.Load(), sum)
	}
	for _, r := range bad {
		if r.Permanent || r.Status != 503 || !strings.Contains(r.Error, "gave up after 4 attempts") {
			t.Fatalf("error line: %+v", r)
		}
	}
	down, cfg.Resume = false, true
	mustRun(t, cfg, 0)
	once(t, rows(t, out), map[string]int{in: 20})
}

func TestResumeSendsOnlyWhatIsMissing(t *testing.T) {
	s, dir := newServer(t), t.TempDir()
	in, out := filepath.Join(dir, "in.jsonl.gz"), filepath.Join(dir, "out.jsonl")
	requestLines(t, in, "x", 1000)
	cfg := cfgFor(s, out, in)
	cfg.Limit = 400
	sum := mustRun(t, cfg, 0)
	if sum.LinesOK != 400 || s.requests.Load() != 400 {
		t.Fatalf("-limit 400: %+v", sum)
	}
	cfg.Limit, cfg.Resume = 0, true
	sum = mustRun(t, cfg, 0)
	if sum.LinesSkipped != 400 || sum.LinesOK != 600 || s.requests.Load() != 1000 {
		t.Fatalf("resume: %d requests in total, want 1000; summary %+v", s.requests.Load(), sum)
	}
	once(t, rows(t, out), map[string]int{in: 1000})
	for state, n := range s.seen {
		if n != 1 {
			t.Fatalf("%s was sent %d times", state, n)
		}
	}
}

func TestResumeRepairsAResultsFileCutByAKill(t *testing.T) {
	s, dir := newServer(t), t.TempDir()
	in, out := filepath.Join(dir, "in.jsonl"), filepath.Join(dir, "out.jsonl")
	requestLines(t, in, "x", 50)
	cfg := cfgFor(s, out, in)
	cfg.Limit = 30
	mustRun(t, cfg, 0)
	data, _ := os.ReadFile(out)
	cut := bytes.LastIndexByte(data[:len(data)-1], '\n') + 1 + 25 // 25 bytes into the last line: a kill in the middle of a write
	os.WriteFile(out, data[:cut], 0o644)
	cfg.Limit, cfg.Resume = 0, true
	sum := mustRun(t, cfg, 0)
	if sum.LinesSkipped != 29 || sum.LinesOK != 21 {
		t.Fatalf("after the cut: %+v", sum)
	}
	once(t, rows(t, out), map[string]int{in: 50}) // rows() fails on a broken line
}

func TestAnExistingResultsFileIsNotOverwritten(t *testing.T) {
	s, dir := newServer(t), t.TempDir()
	in, out := filepath.Join(dir, "in.jsonl"), filepath.Join(dir, "out.jsonl")
	requestLines(t, in, "x", 5)
	mustRun(t, cfgFor(s, out, in), 0)
	before, _ := os.ReadFile(out)
	sum := mustRun(t, cfgFor(s, out, in), 2)
	after, _ := os.ReadFile(out)
	if !strings.Contains(sum.Fatal, "-resume") || !bytes.Equal(before, after) || s.requests.Load() != 5 {
		t.Fatalf("a second run without -resume must refuse and touch nothing: %q", sum.Fatal)
	}
}

func TestCtrlCFinishesWhatIsInFlightAndResumeDoesTheRest(t *testing.T) {
	s, dir := newServer(t), t.TempDir()
	in, out := filepath.Join(dir, "in.jsonl"), filepath.Join(dir, "out.jsonl")
	requestLines(t, in, "x", 2000)
	drain := make(chan struct{})
	var closed sync.Once
	s.delay.Store(int64(time.Millisecond))
	s.before = func(w http.ResponseWriter, r *http.Request, n int64) bool {
		if n == 300 {
			closed.Do(func() { close(drain) })
		}
		return false
	}
	cfg := cfgFor(s, out, in)
	cfg.drain = drain
	sum := mustRun(t, cfg, 130)
	first := rows(t, out)
	if !sum.Interrupted || len(first) < 300 || len(first) >= 2000 || sum.LinesFailed != 0 || int64(len(first)) != s.requests.Load() {
		t.Fatalf("after Ctrl-C: %d result lines, %d requests, summary %+v", len(first), s.requests.Load(), sum)
	}
	cfg.drain, cfg.Resume = nil, true
	mustRun(t, cfg, 0)
	once(t, rows(t, out), map[string]int{in: 2000})
	for state, n := range s.seen {
		if n != 1 {
			t.Fatalf("%s was answered %d times", state, n)
		}
	}
}

func TestASecondCtrlCStopsNowAndResumeDoesTheRest(t *testing.T) {
	s, dir := newServer(t), t.TempDir()
	in, out := filepath.Join(dir, "in.jsonl"), filepath.Join(dir, "out.jsonl")
	requestLines(t, in, "x", 400)
	s.delay.Store(int64(30 * time.Millisecond))
	ctx, cancel := context.WithCancel(context.Background())
	s.before = func(w http.ResponseWriter, r *http.Request, n int64) bool {
		if n == 60 {
			cancel()
		}
		return false
	}
	var log bytes.Buffer
	t0 := time.Now()
	sum, code := Run(ctx, cfgFor(s, out, in), &log)
	if code != 130 || !sum.Interrupted || time.Since(t0) > 5*time.Second {
		t.Fatalf("code %d after %v; %+v\n%s", code, time.Since(t0), sum, log.String())
	}
	answered := len(rows(t, out))
	if answered == 0 || answered >= 400 {
		t.Fatalf("%d lines answered before the stop", answered)
	}
	for _, r := range rows(t, out+".errors.jsonl") {
		if r.Permanent {
			t.Fatalf("a line cut by the stop must be sent again: %+v", r)
		}
	}
	s.delay.Store(0)
	cfg := cfgFor(s, out, in)
	cfg.Resume = true
	mustRun(t, cfg, 0)
	once(t, rows(t, out), map[string]int{in: 400})
}

// ---------- question lines (this repository's data files) ----------

func TestQuestionLinesWithTheSameStateGoInOneRequest(t *testing.T) {
	s, dir := newServer(t), t.TempDir()
	in, out := filepath.Join(dir, "in.jsonl"), filepath.Join(dir, "out.jsonl")
	// The fake server selects what the instruction says. Lines 1-3 share a state, 4-5 share another, 6 is alone, and
	// 7 has the state of 1-3 again but does not follow them: it is its own request.
	lines := []string{
		`{"id":"q1","state":"A","question":{"type":"binary","instruction":"true"},"target":true}`,
		`{"id":"q2","state":"A","question":{"type":"multiclass","instruction":"\"refund\"","candidates":[{"id":"refund","description":"r"},{"id":"cancel","description":"c"}]},"target":"cancel"}`,
		`{"id":"q3","state":"A","question":{"type":"multilabel","instruction":"[\"b\",\"a\"]","candidates":[{"id":"a","description":"a"},{"id":"b","description":"b"}]},"target":["a","b"]}`,
		`{"id":"q1","state":"B","question":{"type":"binary","instruction":"false"},"target":false}`,
		`{"state":"B","question":{"type":"multiclass","instruction":"null","candidates":[{"id":"x","description":"x"},{"id":"y","description":"y"}]},"target":"x"}`,
		`{"id":6,"state":"C","question":{"type":"binary","instruction":"true"}}`,
		`{"id":"q7","state":"A","question":{"type":"multilabel","instruction":"[]","candidates":[{"id":"a","description":"a"}]},"target":[]}`,
	}
	write(t, in, []byte(strings.Join(lines, "\n")+"\n"))
	sum := mustRun(t, cfgFor(s, out, in), 0)
	rs := rows(t, out)
	once(t, rs, map[string]int{in: 7})
	if fmt.Sprint(sortedInts(s.sizes)) != "[1 1 2 3]" || sum.Requests != 4 || sum.Decisions != 7 || sum.InputTokens != 49 {
		t.Fatalf("questions per request %v; summary %+v", s.sizes, sum)
	}
	want := map[int]any{1: true, 2: false, 3: true, 4: true, 5: false, 6: nil, 7: true} // line -> correct (nil: no target)
	for _, r := range rs {
		switch w := want[r.Line]; {
		case w == nil && (r.Correct != nil || r.Target != nil):
			t.Fatalf("line 6 has no target, so no verdict: %+v", r)
		case w != nil && (r.Correct == nil || *r.Correct != w.(bool)):
			t.Fatalf("line %d: correct=%v, want %v", r.Line, r.Correct, w)
		}
		if !bytes.Contains(r.Answer, []byte(`"selected"`)) {
			t.Fatalf("answer: %s", r.Answer)
		}
	}
	a := sum.Accuracy
	if a == nil || a.Scored != 6 || a.Correct != 4 || a.Percent != 66.67 || a.ByType["binary"] != [2]int64{2, 2} ||
		a.ByType["multiclass"] != [2]int64{0, 2} || a.ByType["multilabel"] != [2]int64{2, 2} {
		t.Fatalf("accuracy: %+v", a)
	}
	for _, body := range s.bodies { // the question keeps its own fields and gets an id that is unique in the request
		var req struct {
			Questions []map[string]json.RawMessage `json:"questions"`
		}
		json.Unmarshal(body, &req)
		ids := map[string]bool{}
		for _, q := range req.Questions {
			ids[string(q["id"])] = true
			if q["type"] == nil || q["instruction"] == nil {
				t.Fatalf("question lost a field: %s", body)
			}
		}
		if len(ids) != len(req.Questions) {
			t.Fatalf("duplicate question ids in one request: %s", body)
		}
	}
}

func TestAGroupHoldsAtMostGroupQuestions(t *testing.T) {
	s, dir := newServer(t), t.TempDir()
	in, out := filepath.Join(dir, "in.jsonl"), filepath.Join(dir, "out.jsonl")
	var b bytes.Buffer
	for i := 0; i < 150; i++ {
		b.WriteString(`{"state":"same","question":{"type":"binary","instruction":"true"},"target":true}` + "\n")
	}
	write(t, in, b.Bytes())
	cfg := cfgFor(s, out, in)
	cfg.Group = 64
	sum := mustRun(t, cfg, 0)
	if fmt.Sprint(sortedInts(s.sizes)) != "[22 64 64]" || sum.Accuracy.Percent != 100 {
		t.Fatalf("questions per request %v", s.sizes)
	}
	once(t, rows(t, out), map[string]int{in: 150})
}

func TestAResponseWithoutAnAnswerIsSentAgain(t *testing.T) {
	s, dir := newServer(t), t.TempDir()
	in, out := filepath.Join(dir, "in.jsonl"), filepath.Join(dir, "out.jsonl")
	write(t, in, []byte(`{"state":"A","question":{"type":"binary","instruction":"true"}}`+"\n"+`{"state":"A","question":{"type":"binary","instruction":"true"}}`+"\n"))
	s.before = func(w http.ResponseWriter, r *http.Request, n int64) bool {
		switch n {
		case 1:
			io.WriteString(w, `{"questions":[{"id":"l1","selected":true}],"meta":{}}`) // the second question is missing
		case 2:
			io.WriteString(w, `<html>200 from a proxy, not from the server</html>`)
		default:
			return false
		}
		return true
	}
	sum := mustRun(t, cfgFor(s, out, in), 0)
	rs := rows(t, out)
	once(t, rs, map[string]int{in: 2})
	if sum.Retries != 2 || rs[0].Attempts != 3 {
		t.Fatalf("retries %d, attempts %d", sum.Retries, rs[0].Attempts)
	}
}

// ---------- input ----------

func TestInvalidInputLinesAreReportedWithTheirLineNumber(t *testing.T) {
	s, dir := newServer(t), t.TempDir()
	in, out := filepath.Join(dir, "in.jsonl"), filepath.Join(dir, "out.jsonl")
	requestLines(t, in, "x", 2,
		"this is not json\n",
		`{"questions":{"a":{"type":"noul","instructions":"x"}}}`+"\n", // no state
		`{"state":"s","question":"not an object"}`+"\n",
		`[1,2,3]`+"\n",
		`{"state":"s","question":null}`+"\n", // once stopped the whole run: null became a nil map that was then written to
		`{"id":"last","state":"sx-7","questions":{"a":{"type":"noul","instructions":"x"}}}`) // no newline at the end of the file
	sum := mustRun(t, cfgFor(s, out, in), 1)
	bad := rows(t, out+".errors.jsonl")
	if len(bad) != 5 || sum.LinesInvalid != 5 || sum.LinesOK != 3 || s.requests.Load() != 3 {
		t.Fatalf("%d invalid lines; summary %+v", len(bad), sum)
	}
	got := map[int]string{}
	for _, r := range bad {
		got[r.Line] = r.Error
		if !r.Permanent || r.Status != 0 {
			t.Fatalf("an invalid line is not sent and not sent again: %+v", r)
		}
	}
	if !strings.Contains(got[3], "not a JSON object") || !strings.Contains(got[4], "needs `state`") || !strings.Contains(got[5], "not a JSON object") ||
		!strings.Contains(got[6], "not a JSON object") || !strings.Contains(got[7], "not a JSON object") {
		t.Fatalf("reasons by line: %v", got)
	}
	ok := rows(t, out)
	if len(ok) != 3 || func() bool {
		for _, r := range ok {
			if r.Line == 8 && string(r.ID) == `"last"` {
				return false
			}
		}
		return true
	}() {
		t.Fatalf("the last line, without a newline, must be answered: %+v", ok)
	}
}

func TestAVeryLongLineAndStdin(t *testing.T) {
	s, dir := newServer(t), t.TempDir()
	out := filepath.Join(dir, "out.jsonl")
	long := strings.Repeat("palavra ", 400000) // 3.2 MB of state on one line
	line := fmt.Sprintf(`{"id":1,"state":%q,"questions":{"a":{"type":"noul","instructions":"x"}}}`+"\n", long)
	cfg := cfgFor(s, out, "-")
	cfg.stdin = strings.NewReader(line + line)
	sum := mustRun(t, cfg, 0)
	if sum.LinesOK != 2 || len(s.bodies[0]) < 3_000_000 {
		t.Fatalf("summary %+v, body of %d bytes", sum, len(s.bodies[0]))
	}
	once(t, rows(t, out), map[string]int{"-": 2})
}

func TestWhatIsWrongWithTheCommandIsSaidBeforeAnythingIsSent(t *testing.T) {
	s, dir := newServer(t), t.TempDir()
	in := filepath.Join(dir, "in.jsonl")
	requestLines(t, in, "x", 1)
	for want, cfg := range map[string]Config{
		"-url is required":  {Out: "o", Inputs: []string{in}},
		"http://":           {URL: "34.1.2.3", Out: "o", Inputs: []string{in}},
		"-out is required":  {URL: s.URL, Inputs: []string{in}},
		"one or more input": {URL: s.URL, Out: filepath.Join(dir, "o")},
		"listed twice":      {URL: s.URL, Out: filepath.Join(dir, "o"), Inputs: []string{in, in}},
		"no such file":      {URL: s.URL, Out: filepath.Join(dir, "o"), Inputs: []string{filepath.Join(dir, "missing.jsonl")}},
	} {
		var log bytes.Buffer
		sum, code := Run(context.Background(), cfg, &log)
		if code != 2 || !strings.Contains(sum.Fatal, want) {
			t.Fatalf("want %q, got code %d: %q", want, code, sum.Fatal)
		}
	}
	if s.requests.Load() != 0 {
		t.Fatal("nothing may be sent by a command that is wrong")
	}
	bad := filepath.Join(dir, "bad.jsonl.gz")
	os.WriteFile(bad, []byte("this is not gzip"), 0o644)
	if sum, code := Run(context.Background(), cfgFor(s, filepath.Join(dir, "o2"), bad), io.Discard); code != 2 || !strings.Contains(sum.Fatal, "gzip") {
		t.Fatalf("a .gz that is not gzip: code %d, %q", code, sum.Fatal)
	}
}

// ---------- how many requests are in flight ----------

func TestTheLimiterGrowsWhileAnsweredAndHalvesWhenBusy(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l := newLimiter(ctx, 8, 100, false)
	now := time.Unix(1000, 0)
	l.now = func() time.Time { return now }
	limit := func() int { v, _, _ := l.snapshot(); return v }
	for i := 0; i < 20; i++ {
		l.ok()
	}
	if limit() != 28 { // slow start: one more slot per answer
		t.Fatalf("after 20 answers in slow start: %d, want 28", limit())
	}
	l.busy()
	if limit() != 14 {
		t.Fatalf("after busy: %d, want 14", limit())
	}
	l.busy()
	l.busy()
	if limit() != 14 { // a burst of busy answers from the same second counts once
		t.Fatalf("after a burst of busy: %d, want 14", limit())
	}
	for i := 0; i < 13; i++ {
		l.ok()
	}
	if limit() != 14 {
		t.Fatalf("13 answers after a cut must not grow it yet: %d", limit())
	}
	l.ok()
	if limit() != 15 { // after the first cut: one more slot per full round of answers
		t.Fatalf("a full round of answers: %d, want 15", limit())
	}
	for i := 0; i < 10; i++ {
		now = now.Add(2 * time.Second)
		l.busy()
	}
	if limit() != 1 {
		t.Fatalf("it never goes under one: %d", limit())
	}
	for i := 0; i < 100000; i++ {
		l.ok()
	}
	if limit() != 100 {
		t.Fatalf("it never passes -concurrency: %d", limit())
	}
	f := newLimiter(ctx, 3, 50, true)
	f.busy()
	f.ok()
	if v, _, _ := f.snapshot(); v != 50 {
		t.Fatalf("-fixed keeps the limit: %d", v)
	}
	if v, _, _ := newLimiter(ctx, 0, 4, false).snapshot(); v != 4 {
		t.Fatalf("a start of 0 with a small maximum starts at the maximum: %d", v)
	}
	if v, _, _ := newLimiter(ctx, 500, 64, false).snapshot(); v != 8 {
		t.Fatalf("a start above the maximum falls back to 8: %d", v)
	}
}

func TestTheLimiterNeverLetsMoreInThanItsLimit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	l := newLimiter(ctx, 5, 5, true)
	var in, peak atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if l.acquire(ctx) != nil {
				return
			}
			cur := in.Add(1)
			for {
				p := peak.Load()
				if cur <= p || peak.CompareAndSwap(p, cur) {
					break
				}
			}
			time.Sleep(time.Millisecond)
			in.Add(-1)
			l.release()
		}()
	}
	wg.Wait()
	if peak.Load() != 5 {
		t.Fatalf("peak in flight %d, want 5", peak.Load())
	}
	for i := 0; i < 5; i++ {
		l.acquire(ctx)
	}
	got := make(chan error)
	go func() { got <- l.acquire(ctx) }() // waits: the limiter is full
	select {
	case <-got:
		t.Fatal("acquire returned with the limiter full")
	case <-time.After(20 * time.Millisecond):
	}
	cancel()
	if err := <-got; err == nil {
		t.Fatal("a waiting acquire must end with an error when the run is cancelled")
	}
}

func TestTheToolBacksOffFromAFleetThatSaysItIsBusy(t *testing.T) {
	s, dir := newServer(t), t.TempDir()
	in, out := filepath.Join(dir, "in.jsonl"), filepath.Join(dir, "out.jsonl")
	requestLines(t, in, "x", 1500)
	s.delay.Store(int64(2 * time.Millisecond))
	var busy atomic.Int64
	s.before = func(w http.ResponseWriter, r *http.Request, n int64) bool { // a fleet that can hold 6 requests at a time
		if s.inflight.Load() > 6 {
			busy.Add(1)
			apiError(w, 529, "overloaded_error", "server busy")
			return true
		}
		return false
	}
	cfg := cfgFor(s, out, in)
	cfg.Concurrency, cfg.Start, cfg.Retries = 200, 8, 60
	sum := mustRun(t, cfg, 0)
	once(t, rows(t, out), map[string]int{in: 1500})
	// Without backing off, 200 requests would press on a fleet that holds 6 and lines would run out of retries (the
	// run above would not exit 0). With it, the number in flight stays near what the fleet holds. Measured under the
	// race detector on 1, 2 and 20 CPUs: the tool's peak was 14 to 33, the server's 12 to 19, the final limit 13 to 21.
	// The share of busy answers is not checked: this fake answers "busy" with no Retry-After, so that share follows
	// the machine's speed (15% to 51% seen), while the real server sends Retry-After: 1.
	if busy.Load() == 0 {
		t.Fatal("the fleet never said it was busy: the test did not press on it")
	}
	if sum.ConcurrencyFinal > 64 || sum.ConcurrencyPeak > 64 || s.peak.Load() > 64 {
		t.Fatalf("with a fleet that holds 6: limit ended at %d, peaked at %d, the server saw %d at once (all of 200); want each at most 64",
			sum.ConcurrencyFinal, sum.ConcurrencyPeak, s.peak.Load())
	}

	s2 := newServer(t)
	s2.delay.Store(int64(10 * time.Millisecond))
	out2 := filepath.Join(dir, "out2.jsonl")
	cfg = cfgFor(s2, out2, in)
	cfg.Concurrency, cfg.Start = 40, 2
	sum = mustRun(t, cfg, 0) // a fleet that is never busy: the limit climbs to -concurrency
	// The limit itself is exact: it ends at -concurrency and the server never sees more than that at once. How many
	// requests are in flight at the peak follows the machine's speed (a fast one answers before the next is sent), so
	// the peak is only required to pass the starting limit, which shows the higher limit was used.
	if sum.ConcurrencyFinal != 40 || sum.ConcurrencyPeak <= cfg.Start || sum.ConcurrencyPeak > 40 || s2.peak.Load() > 40 {
		t.Fatalf("with a fleet that is never busy: limit ended at %d (want 40), peaked at %d in flight (want above %d, at most 40), the server saw %d at once (want at most 40)",
			sum.ConcurrencyFinal, sum.ConcurrencyPeak, cfg.Start, s2.peak.Load())
	}
}

// ---------- small parts ----------

func TestFileLineReadsToolLinesAndAnyOtherJSON(t *testing.T) {
	for line, want := range map[string]string{
		`{"file":"a.jsonl","line":12,"status":200}`:              "a.jsonl:12",
		`{"file":"dir/we\"ird \\ name.jsonl","line":7,"id":"x"}`: `dir/we"ird \ name.jsonl:7`,
		`{"line": 3, "file": "b.jsonl"}`:                         "b.jsonl:3",
		`{"file":"a.jsonl","line":0,"status":200}`:               "a.jsonl:0",
		`{"file":"a.jsonl"}`:                                     "",
		`{"file":"a.jsonl","line":"x"}`:                          "",
		`{"file":"a.jsonl","line":12,"status":2`:                 "a.jsonl:12", // cut after the part that matters
		`not json`:                                               "",
		``:                                                       "",
	} {
		file, n, ok := fileLine([]byte(line))
		got := ""
		if ok {
			got = fmt.Sprintf("%s:%d", file, n)
		}
		if got != want {
			t.Fatalf("%s -> %q, want %q", line, got, want)
		}
	}
	d := &doneSet{files: map[string][]uint64{}}
	for _, n := range []int{0, 1, 63, 64, 65, 5_999_999} {
		d.add("f", n)
	}
	for _, n := range []int{0, 1, 63, 64, 65, 5_999_999} {
		if !d.has("f", n) {
			t.Fatalf("line %d was added", n)
		}
	}
	if d.has("f", 2) || d.has("f", 6_000_000) || d.has("g", 1) || d.has("f", -1) || len(d.files["f"])*8 > 1_500_000 {
		t.Fatalf("done set: wrong member, or %d bytes for 6 million lines", len(d.files["f"])*8)
	}
}

func TestSameAnswer(t *testing.T) {
	for _, c := range []struct {
		selected, target string
		want             bool
	}{
		{`true`, `true`, true}, {`false`, `true`, false}, {`"a"`, `"a"`, true}, {`"a"`, `"b"`, false}, {`null`, `"a"`, false},
		{`null`, `null`, false}, {`["a","b"]`, `["b","a"]`, true}, {`["a"]`, `["a","b"]`, false}, {`[]`, `[]`, true},
		{`["a","a"]`, `["a"]`, true}, {`"a"`, `["a"]`, false}, {`[]`, `null`, false}, {``, `true`, false}, {`1`, `1`, true},
	} {
		if got := sameAnswer(json.RawMessage(c.selected), json.RawMessage(c.target)); got != c.want {
			t.Fatalf("selected %s, target %s: %v, want %v", c.selected, c.target, got, c.want)
		}
	}
}

func TestLatencyPercentiles(t *testing.T) {
	r := &run{hist: make([]atomic.Int64, histMS+1)}
	for ms := int64(1); ms <= 100; ms++ {
		r.observe(ms)
	}
	r.observe(9_000_000) // longer than the histogram holds: counted in the last bucket, and kept as the maximum
	lat := r.latency()
	if lat["p50"] != 51 || lat["p90"] != 91 || lat["p99"] != 100 || lat["max"] != 9_000_000 || lat["mean"] != (5050+9_000_000)/101 {
		t.Fatalf("latency: %v", lat)
	}
	if empty := (&run{hist: make([]atomic.Int64, histMS+1)}).latency(); empty["p50"] != 0 || empty["mean"] != 0 {
		t.Fatalf("no request yet: %v", empty)
	}
}

func sortedInts(v []int) []int {
	out := append([]int(nil), v...)
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}
