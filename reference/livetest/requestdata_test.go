package livetest

// Request data leaving the request: where each class of field may travel.
// ReportClientFault (users_business.proto) takes one field of each class —
// an unlabelled message, a gdpr contact e-mail and two sensitive decoys, a
// `type: SECRET` device secret and a hand-labelled `sensitive` plan — and its
// handler reports the fault to error tracking with the whole request. Three
// places are read back:
//
//   - the error report, at a fake Sentry this package serves on the stack's
//     network (compose.yaml points the business tier's W17_SENTRY_DSN at it);
//   - the request event stream, read off JetStream as bytes;
//   - the domain's own request consumers, an audit trail and a usage log in
//     Redis (the app domain's requestaudit package).
//
// In each the message and the e-mail are present and neither decoy is.

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/redis/go-redis/v9"

	"github.com/wandering-compiler/sdk/go/lib/sysevents"
)

var (
	natsURL   = env("NATS_URL", "nats://nats:4222")
	redisAddr = env("AUDIT_REDIS_ADDR", "app-redis:6379")
	// sentryAddr is where the fake Sentry listens; run.sh gives this
	// package's container the name the stack's DSN dials.
	sentryAddr = env("FAKE_SENTRY_ADDR", ":8090")
)

const faultMethod = "/e2e.app.users.UsersService/ReportClientFault"

// sentry is the fake Sentry: every envelope it was sent, as bytes.
var sentry = &fakeSentry{}

type fakeSentry struct {
	mu        sync.Mutex
	envelopes [][]byte
}

// startFakeSentry listens for error reports, the way Sentry's ingest does:
// one envelope per POST to /api/<project>/envelope/.
func startFakeSentry() error {
	ln, err := net.Listen("tcp", sentryAddr)
	if err != nil {
		return err
	}
	go func() {
		_ = http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body io.Reader = r.Body
			if r.Header.Get("Content-Encoding") == "gzip" {
				zr, err := gzip.NewReader(r.Body)
				if err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				body = zr
			}
			raw, err := io.ReadAll(body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			sentry.mu.Lock()
			sentry.envelopes = append(sentry.envelopes, raw)
			sentry.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{}`))
		}))
	}()
	return nil
}

// sentryEvent is the part of a Sentry event the assertions read. sentry-go
// sends `exception` as a bare list of exceptions.
type sentryEvent struct {
	Exception []struct {
		Value string `json:"value"`
	} `json:"exception"`
	Tags     map[string]string `json:"tags"`
	Contexts struct {
		Request struct {
			Method string         `json:"method"`
			Type   string         `json:"type"`
			Data   map[string]any `json:"data"`
		} `json:"request"`
	} `json:"contexts"`
}

// eventFor waits for the report whose exception names reportID and returns
// it with the whole envelope it came in.
func (s *fakeSentry) eventFor(t *testing.T, reportID string) (sentryEvent, []byte) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		s.mu.Lock()
		envs := append([][]byte(nil), s.envelopes...)
		s.mu.Unlock()
		for _, env := range envs {
			// An envelope is newline-separated JSON: its header, then a
			// header and a payload per item.
			sc := bufio.NewScanner(bytes.NewReader(env))
			sc.Buffer(nil, 1<<22)
			for sc.Scan() {
				var ev sentryEvent
				if json.Unmarshal(sc.Bytes(), &ev) != nil {
					continue
				}
				for _, v := range ev.Exception {
					if strings.Contains(v.Value, reportID) {
						return ev, env
					}
				}
			}
		}
		if time.Now().After(deadline) {
			var heads []string
			for _, env := range envs {
				heads = append(heads, fmt.Sprintf("%.400s", env))
			}
			t.Fatalf("no error report for %s reached the fake Sentry; %d envelopes arrived:\n%s", reportID, len(envs), strings.Join(heads, "\n---\n"))
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// fault is one ReportClientFault request; every value carries the run's
// nonce, so an assertion finds this request's and no other's.
type fault struct {
	Message      string `json:"message"`
	ContactEmail string `json:"contact_email"`
	DeviceSecret string `json:"device_secret"`
	PlanTerms    string `json:"plan_terms"`
	ContactName  string `json:"contact_name"`
}

func newFault(nonce string) fault {
	return fault{
		Message:      "the editor crashed " + nonce,
		ContactEmail: "fault-" + nonce + "@reference.example",
		DeviceSecret: "SECRET-decoy-" + nonce,
		PlanTerms:    "PLAN-decoy-" + nonce + " 1299 EUR/month",
		ContactName:  "Ada " + nonce,
	}
}

// decoys are the values that must never leave a request.
func (f fault) decoys() []string { return []string{f.DeviceSecret, f.PlanTerms} }

func reportFault(t *testing.T, token string, f fault) string {
	t.Helper()
	body, _ := json.Marshal(f)
	raw := send(t, http.MethodPost, "/api/v1/context/faults", token, "application/json", bytes.NewReader(body), http.StatusOK)
	var resp struct {
		ReportID string `json:"report_id"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil || resp.ReportID == "" {
		t.Fatalf("fault report answer %s: %v", raw, err)
	}
	return resp.ReportID
}

func nonce() string { return fmt.Sprintf("%d", time.Now().UnixNano()) }

func assertAbsent(t *testing.T, where string, data []byte, decoys []string) {
	t.Helper()
	for _, d := range decoys {
		if bytes.Contains(data, []byte(d)) {
			t.Errorf("%s carries the sensitive value %q", where, d)
		}
	}
}

// The error report carries the request it was raised for: the method, the
// caller, the message and the gdpr e-mail — and neither sensitive decoy,
// anywhere in what was sent.
func TestRequestData_TheErrorReportCarriesTheRequestWithoutItsSensitiveFields(t *testing.T) {
	token := signUp(t)
	f := newFault(nonce())
	id := reportFault(t, token, f)

	ev, envelope := sentry.eventFor(t, id)
	assertAbsent(t, "the error report", envelope, f.decoys())

	req := ev.Contexts.Request
	if req.Method != faultMethod || req.Type != "e2e.app.users.ReportClientFaultReq" {
		t.Errorf("request context names %q (%s), want %s", req.Method, req.Type, faultMethod)
	}
	if req.Data["message"] != f.Message || req.Data["contact_email"] != f.ContactEmail || req.Data["contact_name"] != f.ContactName {
		t.Errorf("request context data %v: want the message, the e-mail and the name", req.Data)
	}
	for _, k := range []string{"device_secret", "plan_terms"} {
		if _, ok := req.Data[k]; ok {
			t.Errorf("request context data has the sensitive field %s", k)
		}
	}
	if ev.Tags["method"] != faultMethod || ev.Tags["user_id"] == "" {
		t.Errorf("report tags %v: want the method and the caller's user_id", ev.Tags)
	}
}

// readStream reads every message the domain's system-event stream holds now
// (sysevents.Channel, codegen 0.3: the request records travel there, and the
// domain's request consumers get them decoded through eventlog's adapter), as
// bytes: what this package checks of the stream itself is what a message may
// carry, and when it is there.
func readStream(t *testing.T) (raw [][]byte) {
	t.Helper()
	nc, err := nats.Connect(natsURL)
	if err != nil {
		t.Fatalf("NATS: %v", err)
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	stream, err := js.Stream(ctx, sysevents.Channel)
	if err != nil {
		t.Fatalf("stream %s: %v", sysevents.Channel, err)
	}
	info, err := stream.Info(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for seq := info.State.FirstSeq; seq <= info.State.LastSeq && info.State.Msgs > 0; seq++ {
		m, err := stream.GetMsg(ctx, seq)
		if err != nil {
			continue // deleted by the stream's limits
		}
		raw = append(raw, m.Data)
	}
	return raw
}

// auditEntry is one entry of the domain's audit trail or usage log, as the
// requestaudit consumers write it.
type auditEntry struct {
	API              string `json:"api"`
	Method           string `json:"method"`
	UserID           string `json:"user_id"`
	HTTPStatus       int32  `json:"http_status"`
	MarketingConsent *bool  `json:"marketing_consent"`
	Route            string `json:"route"`
	Start            string `json:"start"`
	DurationMicros   int64  `json:"duration_micros"`
	MessagesSent     int64  `json:"messages_sent"`
	MessagesReceived int64  `json:"messages_received"`
	Response         struct {
		ReportID string `json:"reportId"`
	} `json:"response"`
	line string
}

// entries is every entry of key now.
func entries(t *testing.T, rdb *redis.Client, key string) []auditEntry {
	t.Helper()
	lines, err := rdb.LRange(context.Background(), key, 0, -1).Result()
	if err != nil {
		t.Fatalf("%s: %v", key, err)
	}
	out := make([]auditEntry, 0, len(lines))
	for _, l := range lines {
		var e auditEntry
		if err := json.Unmarshal([]byte(l), &e); err != nil {
			t.Fatalf("%s entry %s: %v", key, l, err)
		}
		e.line = l
		out = append(out, e)
	}
	return out
}

// Every fault report of the run is in the system-event stream the moment it
// is answered — the method audits synchronously, so its record is stored
// before the response is written — with the e-mail and the response, and no
// message of the stream carries either decoy. The domain's consumers get each
// one decoded: a signed-in request serves audit and marketing, an anonymous
// one audit only, no entry carries a marketing consent (the auth plugin keeps
// none), the admin's requests are recorded, and EchoRequestContext, excluded
// from recording, is not.
func TestRequestData_TheStreamHoldsEveryRequestWithoutItsSensitiveFields(t *testing.T) {
	token := signUp(t)
	n := nonce()
	faults := make([]fault, 3)
	ids := make([]string, len(faults))
	for i := range faults {
		faults[i] = newFault(fmt.Sprintf("%s-%d", n, i))
		ids[i] = reportFault(t, token, faults[i])
	}

	// No wait: an asynchronous record would still be in its batch.
	raw := readStream(t)
	for _, m := range raw {
		for _, f := range faults {
			assertAbsent(t, "a stream message", m, f.decoys())
		}
	}
	for i, f := range faults {
		found := false
		for _, m := range raw {
			if bytes.Contains(m, []byte(f.ContactEmail)) && bytes.Contains(m, []byte(ids[i])) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("fault report %d is not in the stream when it is answered", i)
		}
	}

	rdb := redis.NewClient(&redis.Options{Addr: redisAddr})
	defer rdb.Close()
	for i, f := range faults {
		for _, key := range []string{"reference:request-audit", "reference:request-usage"} {
			line := waitForEntry(t, rdb, key, f.ContactEmail)
			assertAbsent(t, key, []byte(line), f.decoys())
			var e auditEntry
			if err := json.Unmarshal([]byte(line), &e); err != nil {
				t.Fatalf("entry %s: %v", line, err)
			}
			if e.API != "REQUEST_API_REST" || e.Method != faultMethod || e.UserID == "" || e.HTTPStatus != http.StatusOK || e.Route == "" {
				t.Errorf("%s entry %s: want the REST call, the caller, status 200 and the route", key, line)
			}
			if !strings.Contains(line, f.Message) || !strings.Contains(line, f.ContactName) || e.Response.ReportID != ids[i] {
				t.Errorf("%s entry of fault %d lacks its message, its name or its response: %s", key, i, line)
			}
		}
	}

	// The suite before this package sent anonymous requests too (failed
	// sign-ins, reads without a token): audit records them, marketing does not.
	audit := entries(t, rdb, "reference:request-audit")
	anonymous, admin := 0, false
	for _, e := range audit {
		if e.MarketingConsent != nil {
			t.Errorf("audit entry carries a marketing consent the auth plugin does not keep: %s", e.line)
		}
		if e.API == "REQUEST_API_REST" && e.UserID == "" {
			anonymous++
		}
		// The suite drove the admin too, and it records. (Its MCP scenarios
		// are skipped — the surface binds tokens to device keys.)
		admin = admin || e.API == "REQUEST_API_ADMIN"
		// The suite called EchoRequestContext (cases 0501–0505); it is
		// excluded from recording.
		if e.Method == "/e2e.app.users.UsersService/EchoRequestContext" {
			t.Errorf("EchoRequestContext is excluded from recording, and it is in the audit trail: %s", e.line)
		}
	}
	if anonymous == 0 {
		t.Errorf("no anonymous REST request in the audit trail (%d entries)", len(audit))
	}
	if !admin {
		t.Errorf("no admin request in the audit trail (%d entries)", len(audit))
	}
	for _, e := range entries(t, rdb, "reference:request-usage") {
		if e.UserID == "" {
			t.Errorf("an anonymous request reached the usage log (marketing serves signed-in requests only): %s", e.line)
		}
		if e.MarketingConsent != nil {
			t.Errorf("usage entry carries a marketing consent the auth plugin does not keep: %s", e.line)
		}
	}
}

// The domain's request consumers, decoding with the method's own types, get
// the fault report as JSON, with the e-mail and without the decoys: the audit
// trail and the usage log (marketing), whose entry carries no consent.
func TestRequestData_TheDomainsConsumersKeepTheTrailAndTheUsage(t *testing.T) {
	token := signUp(t)
	f := newFault(nonce())
	id := reportFault(t, token, f)

	rdb := redis.NewClient(&redis.Options{Addr: redisAddr})
	defer rdb.Close()
	for _, key := range []string{"reference:request-audit", "reference:request-usage"} {
		t.Run(key, func(t *testing.T) {
			line := waitForEntry(t, rdb, key, f.ContactEmail)
			assertAbsent(t, key, []byte(line), f.decoys())
			var e struct {
				API              string `json:"api"`
				Method           string `json:"method"`
				UserID           string `json:"user_id"`
				MarketingConsent *bool  `json:"marketing_consent"`
				Request          struct {
					Message      string `json:"message"`
					ContactEmail string `json:"contactEmail"`
				} `json:"request"`
				Response struct {
					ReportID string `json:"reportId"`
				} `json:"response"`
			}
			if err := json.Unmarshal([]byte(line), &e); err != nil {
				t.Fatalf("entry %s: %v", line, err)
			}
			if e.Method != faultMethod || e.API != "REQUEST_API_REST" || e.UserID == "" || e.MarketingConsent != nil ||
				e.Request.Message != f.Message || e.Request.ContactEmail != f.ContactEmail || e.Response.ReportID != id {
				t.Errorf("entry %s", line)
			}
		})
	}
}

// waitForEntry returns the first entry of the list that contains needle,
// waiting for the consumer to append it.
func waitForEntry(t *testing.T, rdb *redis.Client, key, needle string) string {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		lines, err := rdb.LRange(context.Background(), key, 0, -1).Result()
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		for _, line := range lines {
			if strings.Contains(line, needle) {
				return line
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the fault report never reached %s (%d entries)", key, len(lines))
		}
		time.Sleep(200 * time.Millisecond)
	}
}

const streamTasksMethod = "/e2e.app.tasks.TasksService/StreamTasks"

// A stream is ONE record, written when it closes, with its total duration
// and the messages it carried: the server-sent events this client read are
// the record's messages_sent, and an SSE client sends none.
func TestRequestData_AStreamIsOneRecordWithItsMessages(t *testing.T) {
	token := signUp(t)
	opened := time.Now()
	// User 1's tasks: every other case writes there, so the stream has frames.
	req, err := http.NewRequest(http.MethodGet, gateway+"/api/v1/tasks/stream?user_id=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := api.Do(req, token)
	if err != nil {
		t.Fatalf("open the stream: %v", err)
	}
	frames := 0
	errored := false
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: error"):
			errored = true
		case strings.HasPrefix(line, "data:") && !errored:
			frames++
		}
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || errored {
		t.Fatalf("stream status %d, error frame %v", resp.StatusCode, errored)
	}
	if frames == 0 {
		t.Fatal("the stream sent no frame: nothing to count")
	}

	// Recorded asynchronously, once the stream closed, and handed to the
	// domain's audit consumer.
	rdb := redis.NewClient(&redis.Options{Addr: redisAddr})
	defer rdb.Close()
	var got *auditEntry
	deadline := time.Now().Add(30 * time.Second)
	for got == nil && time.Now().Before(deadline) {
		for _, e := range entries(t, rdb, "reference:request-audit") {
			start, err := time.Parse(time.RFC3339Nano, e.Start)
			if e.Method == streamTasksMethod && err == nil && !start.Before(opened.Add(-time.Second)) && e.UserID != "" {
				e := e
				got = &e
			}
		}
		if got == nil {
			time.Sleep(200 * time.Millisecond)
		}
	}
	if got == nil {
		t.Fatalf("no record of the stream opened at %s", opened.Format(time.RFC3339Nano))
	}
	if got.MessagesSent != int64(frames) || got.MessagesReceived != 0 {
		t.Errorf("record counts sent %d received %d, the client read %d frames and sent none", got.MessagesSent, got.MessagesReceived, frames)
	}
	if got.HTTPStatus != http.StatusOK || got.Route != "/api/v1/tasks/stream" || got.DurationMicros <= 0 {
		t.Errorf("record %s: want status 200, the route and a duration", got.line)
	}
}
