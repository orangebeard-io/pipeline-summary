package app

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/orangebeard-io/pipeline-summary/internal/summary"
)

type recorder struct {
	markdown string
	outcomes []summary.Outcome
	err      error
	calls    int
}

func (r *recorder) Publish(ctx context.Context, markdown string, outcomes []summary.Outcome) error {
	r.calls++
	r.markdown, r.outcomes = markdown, outcomes
	return r.err
}

func writeFile(t *testing.T, content string) string {
	path := filepath.Join(t.TempDir(), "run-info.jsonl")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func server(t *testing.T, status int, body string) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return s
}

func line(endpoint, uuid string) string {
	return `{"testRunUUID":"` + uuid + `","testRunId":7,"status":"ACCEPTED","project":"p","endpoint":"` + endpoint + `/acme"}` + "\n"
}

func run(cfg Config, p *recorder) (int, string) {
	var log bytes.Buffer
	cfg.Timeout = 2 * time.Second
	return Run(context.Background(), cfg, p, &log), log.String()
}

const okBody = `{"testRunId":7,"testRunUUID":"u","testSetName":"set","status":"PASSED","passed":3}`

func TestRunsAreFetchedAndPublishedInTheOrderOfTheFile(t *testing.T) {
	s := server(t, 200, okBody)
	p := &recorder{}

	code, _ := run(Config{RunInfoFile: writeFile(t, line(s.URL, "a")+line(s.URL, "b")), Token: "t"}, p)

	if code != 0 || p.calls != 1 || len(p.outcomes) != 2 {
		t.Fatalf("code=%d calls=%d outcomes=%d", code, p.calls, len(p.outcomes))
	}
	if p.outcomes[0].Entry.UUID() != "a" || p.outcomes[1].Entry.UUID() != "b" {
		t.Errorf("order: %s %s", p.outcomes[0].Entry.UUID(), p.outcomes[1].Entry.UUID())
	}
	if !strings.Contains(p.markdown, "✅ PASSED") {
		t.Errorf("markdown:\n%s", p.markdown)
	}
}

func TestAMissingFileIsReportedNotFailed(t *testing.T) {
	p := &recorder{}

	code, _ := run(Config{RunInfoFile: filepath.Join(t.TempDir(), "nope"), Token: "t"}, p)

	if code != 0 || p.calls != 1 || !strings.Contains(p.markdown, "No Orangebeard test run was recorded") {
		t.Errorf("code=%d calls=%d markdown:\n%s", code, p.calls, p.markdown)
	}
}

func TestAWrongTokenNeverFailsThePipelineOrLeaksTheToken(t *testing.T) {
	s := server(t, 401, "")
	p := &recorder{}

	code, log := run(Config{RunInfoFile: writeFile(t, line(s.URL, "a")), Token: "obp_secret"}, p)

	if code != 0 || !strings.Contains(p.markdown, "Could not be fetched") {
		t.Errorf("code=%d markdown:\n%s", code, p.markdown)
	}
	if strings.Contains(p.markdown+log, "obp_secret") {
		t.Errorf("token leaked:\n%s\n%s", p.markdown, log)
	}
}

func TestAFailingPublisherIsLoggedAndNeverFailsThePipeline(t *testing.T) {
	s := server(t, 200, okBody)
	p := &recorder{err: errors.New("boom obp_secret")}

	code, log := run(Config{RunInfoFile: writeFile(t, line(s.URL, "a")), Token: "obp_secret"}, p)

	if code != 0 || !strings.Contains(log, "boom") || strings.Contains(log, "obp_secret") {
		t.Errorf("code=%d log=%q", code, log)
	}
}

func TestAMissingTokenIsReportedPerRunWithoutRequests(t *testing.T) {
	p := &recorder{}

	code, _ := run(Config{RunInfoFile: writeFile(t, line("http://127.0.0.1:1", "a"))}, p)

	if code != 0 || !strings.Contains(p.markdown, "Could not be fetched") {
		t.Errorf("code=%d markdown:\n%s", code, p.markdown)
	}
}

func TestUnreadableLinesAreReportedAndTheRestIsStillPublished(t *testing.T) {
	s := server(t, 200, okBody)
	p := &recorder{}

	run(Config{RunInfoFile: writeFile(t, "garbage\n"+line(s.URL, "a")), Token: "t"}, p)

	if len(p.outcomes) != 1 || !strings.Contains(p.markdown, "line 1 is not a run info entry") {
		t.Errorf("markdown:\n%s", p.markdown)
	}
}
