// Package summary fetches the pipeline summary of a run from the Orangebeard test results api.
package summary

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/orangebeard-io/pipeline-summary/internal/runinfo"
)

// State is what became of one run.
type State int

const (
	// Ready: the summary was fetched.
	Ready State = iota
	// NotReady: the run is known, but was not processed before the deadline.
	NotReady
	// Unknown: the test results api does not know the run (a retry will not help).
	Unknown
	// Failed: the summary could not be fetched.
	Failed
	// NotRecorded: the client never recorded the run (NOT_STARTED) or the server said it does not exist (NOT_FOUND).
	NotRecorded
)

// Summary is the body of the summary endpoint.
type Summary struct {
	TestRunID   int64      `json:"testRunId"`
	TestRunUUID string     `json:"testRunUUID"`
	TestSetName string     `json:"testSetName"`
	Status      string     `json:"status"`
	StartTime   *time.Time `json:"startTime"`
	EndTime     *time.Time `json:"endTime"`
	Passed      int        `json:"passed"`
	Failed      int        `json:"failed"`
	Skipped     int        `json:"skipped"`
	Interrupted int        `json:"interrupted"`
	URL         string     `json:"url"`
}

// Outcome is the result for one entry of the run info file.
type Outcome struct {
	Entry   runinfo.Entry
	State   State
	Summary *Summary
	// Detail says why, for every state but Ready. It never holds the token.
	Detail string
}

// Client fetches summaries with one personal access token, within one deadline per run.
type Client struct {
	token   string
	timeout time.Duration
	http    *http.Client
	sleep   func(ctx context.Context, d time.Duration)
}

// New makes a client. timeout bounds the whole wait for one run.
func New(token string, timeout time.Duration) *Client {
	return &Client{
		token:   token,
		timeout: timeout,
		http:    &http.Client{Timeout: 20 * time.Second},
		sleep: func(ctx context.Context, d time.Duration) {
			select {
			case <-time.After(d):
			case <-ctx.Done():
			}
		},
	}
}

// Fetch never returns an error: every problem is an Outcome, so one run cannot hide the others.
func (c *Client) Fetch(ctx context.Context, entry runinfo.Entry) Outcome {
	switch entry.Status {
	case "NOT_STARTED":
		reason := entry.Reason
		if reason == "" {
			reason = "no reason given"
		}
		return Outcome{Entry: entry, State: NotRecorded, Detail: "the test run could not be started (" + reason + ")"}
	case "NOT_FOUND":
		return Outcome{Entry: entry, State: NotRecorded, Detail: "Orangebeard did not know this test run when it was finished"}
	}
	if entry.UUID() == "" || entry.Endpoint == "" || entry.Project == "" {
		return Outcome{Entry: entry, State: Failed, Detail: "the run info entry has no endpoint, project or test run UUID"}
	}

	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	target := strings.TrimRight(entry.Endpoint, "/") + "/test-results/pipeline/" + url.PathEscape(entry.Project) +
		"/test-run/" + url.PathEscape(entry.UUID()) + "/summary"

	var last string
	for {
		state, summary, delay, detail := c.once(ctx, target)
		switch state {
		case Ready:
			return Outcome{Entry: entry, State: Ready, Summary: summary}
		case Unknown, Failed:
			return Outcome{Entry: entry, State: state, Detail: detail}
		}
		if ctx.Err() != nil {
			// the deadline ended this request: keep the reason of the one before
			return c.timedOut(entry, last)
		}
		last = detail
		c.sleep(ctx, delay)
		if ctx.Err() != nil {
			return c.timedOut(entry, last)
		}
	}
}

func (c *Client) timedOut(entry runinfo.Entry, last string) Outcome {
	state := NotReady
	detail := "the results were not processed within the time limit"
	if last != "" {
		detail = last + ": not resolved within the time limit"
		state = Failed
	}
	return Outcome{Entry: entry, State: state, Detail: detail}
}

// once makes one request. NotReady in the returned state means "ask again after delay"; last is the reason for a retry
// that is not simply "not processed yet".
func (c *Client) once(ctx context.Context, target string) (State, *Summary, time.Duration, string) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return Failed, nil, 0, "the summary address is invalid"
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	request.Header.Set("Accept", "application/json")

	response, err := c.http.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return NotReady, nil, 0, ""
		}
		return NotReady, nil, retryDelay(""), "Orangebeard could not be reached"
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))

	switch {
	case response.StatusCode == http.StatusOK:
		var s Summary
		if err := json.Unmarshal(body, &s); err != nil {
			return Failed, nil, 0, "the summary could not be read"
		}
		return Ready, &s, 0, ""
	case response.StatusCode == http.StatusAccepted:
		return NotReady, nil, retryDelay(response.Header.Get("Retry-After")), ""
	case response.StatusCode == http.StatusNotFound:
		return Unknown, nil, 0, "Orangebeard does not know this test run in this project"
	case response.StatusCode == http.StatusServiceUnavailable:
		return NotReady, nil, retryDelay(response.Header.Get("Retry-After")), "Orangebeard is unavailable"
	case response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
		return Failed, nil, 0, fmt.Sprintf("HTTP %d: the token is not accepted for this project (it needs the LISTENER or DATA scope and the member role)", response.StatusCode)
	default:
		return Failed, nil, 0, fmt.Sprintf("HTTP %d", response.StatusCode)
	}
}

// retryDelay honors Retry-After within sane bounds: a missing or unreadable value is 5 seconds.
func retryDelay(header string) time.Duration {
	seconds, err := strconv.Atoi(strings.TrimSpace(header))
	if err != nil {
		return 5 * time.Second
	}
	if seconds < 1 {
		seconds = 1
	}
	if seconds > 30 {
		seconds = 30
	}
	return time.Duration(seconds) * time.Second
}
