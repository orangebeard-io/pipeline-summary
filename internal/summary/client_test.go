package summary

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/orangebeard-io/pipeline-summary/internal/runinfo"
)

const okBody = `{"testRunId":7,"testRunUUID":"u1","testSetName":"set","status":"FAILED","passed":8,"failed":2,"skipped":1,"interrupted":0,"url":"https://app.orangebeard.io/acme/p/p/test-results/7"}`

func entryFor(server *httptest.Server, uuid string) runinfo.Entry {
	return runinfo.Entry{TestRunUUIDValue: &uuid, TestRunID: 7, Status: "ACCEPTED", Project: "my project", Endpoint: server.URL + "/acme"}
}

func fast(c *Client) *Client {
	c.sleep = func(ctx context.Context, d time.Duration) {}
	return c
}

func TestAReadyRunIsFetchedWithTheTokenAndTheEntrysOwnEndpoint(t *testing.T) {
	var path, auth, accept string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth, accept = r.URL.EscapedPath(), r.Header.Get("Authorization"), r.Header.Get("Accept")
		w.Write([]byte(okBody))
	}))
	defer server.Close()

	outcome := fast(New("obp_secret", 5*time.Second)).Fetch(context.Background(), entryFor(server, "u1"))

	if outcome.State != Ready || outcome.Summary.Failed != 2 || outcome.Summary.TestSetName != "set" {
		t.Fatalf("outcome = %+v", outcome)
	}
	if path != "/acme/test-results/pipeline/my%20project/test-run/u1/summary" {
		t.Errorf("path = %s", path)
	}
	if auth != "Bearer obp_secret" || accept != "application/json" {
		t.Errorf("auth=%q accept=%q", auth, accept)
	}
}

func TestAnAcceptedAnswerIsRetriedAfterTheAdvertisedDelay(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) < 3 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Write([]byte(okBody))
	}))
	defer server.Close()
	var waits []time.Duration
	c := New("t", 5*time.Second)
	c.sleep = func(ctx context.Context, d time.Duration) { waits = append(waits, d) }

	outcome := c.Fetch(context.Background(), entryFor(server, "u1"))

	if outcome.State != Ready || calls != 3 {
		t.Fatalf("state=%v calls=%d", outcome.State, calls)
	}
	if len(waits) != 2 || waits[0] != 7*time.Second {
		t.Errorf("waits = %v", waits)
	}
}

func TestTheRetryDelayHasSaneBounds(t *testing.T) {
	for header, want := range map[string]time.Duration{"": 5 * time.Second, "abc": 5 * time.Second, "0": time.Second, "3": 3 * time.Second, "9999": 30 * time.Second} {
		if got := retryDelay(header); got != want {
			t.Errorf("retryDelay(%q) = %v, want %v", header, got, want)
		}
	}
}

func TestAnUnprocessedRunAtTheDeadlineIsNotReady(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusAccepted) }))
	defer server.Close()
	c := New("t", 50*time.Millisecond)
	c.sleep = func(ctx context.Context, d time.Duration) { time.Sleep(20 * time.Millisecond) }

	outcome := c.Fetch(context.Background(), entryFor(server, "u1"))

	if outcome.State != NotReady {
		t.Fatalf("state = %v", outcome.State)
	}
}

func TestAnUnknownRunIsNotRetried(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	outcome := fast(New("t", 5*time.Second)).Fetch(context.Background(), entryFor(server, "u1"))

	if outcome.State != Unknown || calls != 1 {
		t.Fatalf("state=%v calls=%d", outcome.State, calls)
	}
}

func TestAClientErrorIsReportedWithoutRetryAndWithoutTheToken(t *testing.T) {
	for _, status := range []int{401, 403, 400} {
		var calls int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&calls, 1)
			w.WriteHeader(status)
			w.Write([]byte("echo obp_secret"))
		}))
		outcome := fast(New("obp_secret", 5*time.Second)).Fetch(context.Background(), entryFor(server, "u1"))
		server.Close()

		if outcome.State != Failed || calls != 1 || strings.Contains(outcome.Detail, "obp_secret") {
			t.Errorf("status %d: %+v calls=%d", status, outcome, calls)
		}
	}
}

func TestAnUnavailableServiceIsRetried(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(okBody))
	}))
	defer server.Close()

	outcome := fast(New("t", 5*time.Second)).Fetch(context.Background(), entryFor(server, "u1"))

	if outcome.State != Ready || calls != 2 {
		t.Fatalf("state=%v calls=%d", outcome.State, calls)
	}
}

func TestUnreadableJsonAndConnectionErrorsFailWithoutTheToken(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>")) }))
	defer bad.Close()
	outcome := fast(New("obp_secret", time.Second)).Fetch(context.Background(), entryFor(bad, "u1"))
	if outcome.State != Failed {
		t.Errorf("unreadable body: %+v", outcome)
	}

	gone := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	e := entryFor(gone, "u1")
	gone.Close()
	c := New("obp_secret", 30*time.Millisecond)
	c.sleep = func(ctx context.Context, d time.Duration) { time.Sleep(10 * time.Millisecond) }
	outcome = c.Fetch(context.Background(), e)
	if outcome.State != Failed || strings.Contains(outcome.Detail, "obp_secret") {
		t.Errorf("connection error: %+v", outcome)
	}
}

func TestRunsThatNeedNoRequestAreReportedAsTheyAre(t *testing.T) {
	c := fast(New("t", time.Second))
	notStarted := c.Fetch(context.Background(), runinfo.Entry{Status: "NOT_STARTED", Reason: "HTTP 401", Project: "p", Endpoint: "http://127.0.0.1:1"})
	notFound := c.Fetch(context.Background(), runinfo.Entry{Status: "NOT_FOUND", Project: "p", Endpoint: "http://127.0.0.1:1"})

	if notStarted.State != NotRecorded || !strings.Contains(notStarted.Detail, "HTTP 401") {
		t.Errorf("not started: %+v", notStarted)
	}
	if notFound.State != NotRecorded {
		t.Errorf("not found: %+v", notFound)
	}
}

func TestAnEntryWithoutAnEndpointOrUuidFailsClearly(t *testing.T) {
	outcome := fast(New("t", time.Second)).Fetch(context.Background(), runinfo.Entry{Status: "ACCEPTED", Project: "p"})
	if outcome.State != Failed {
		t.Errorf("%+v", outcome)
	}
}
