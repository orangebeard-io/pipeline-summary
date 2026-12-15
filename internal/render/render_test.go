package render

import (
	"strings"
	"testing"
	"time"

	"github.com/orangebeard-io/pipeline-summary/internal/runinfo"
	"github.com/orangebeard-io/pipeline-summary/internal/summary"
)

func at(s string) *time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return &t
}

func ready(status, name string, passed, failed, skipped int, url string) summary.Outcome {
	return summary.Outcome{State: summary.Ready, Summary: &summary.Summary{
		TestRunID: 7, TestSetName: name, Status: status, Passed: passed, Failed: failed, Skipped: skipped,
		StartTime: at("2026-01-01T10:00:00Z"), EndTime: at("2026-01-01T10:01:05Z"), URL: url,
	}}
}

func TestAReadyRunShowsStatusCountsDurationAndLink(t *testing.T) {
	md := Markdown([]summary.Outcome{ready("FAILED", "api tests", 8, 2, 1, "https://app.orangebeard.io/acme/p/p/test-results/7")}, nil)

	for _, want := range []string{
		"### Orangebeard test results",
		"| api tests | ❌ FAILED | 8 | 2 | 1 | 0 | 1m 5s | [#7](https://app.orangebeard.io/acme/p/p/test-results/7) |",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("missing %q in:\n%s", want, md)
		}
	}
}

func TestEveryRunStateIsVisible(t *testing.T) {
	notStarted := summary.Outcome{State: summary.NotRecorded, Detail: "the test run could not be started (HTTP 401)", Entry: runinfo.Entry{Project: "demo"}}
	pending := summary.Outcome{State: summary.NotReady, Detail: "the results were not processed within the time limit", Entry: runinfo.Entry{Project: "demo", URL: "https://x/p/demo/test-results/9"}}
	unknown := summary.Outcome{State: summary.Unknown, Detail: "Orangebeard does not know this test run in this project", Entry: runinfo.Entry{Project: "demo"}}
	failed := summary.Outcome{State: summary.Failed, Detail: "HTTP 403: nope", Entry: runinfo.Entry{Project: "demo"}}

	md := Markdown([]summary.Outcome{ready("PASSED", "unit", 3, 0, 0, ""), notStarted, pending, unknown, failed}, nil)

	for _, want := range []string{"✅ PASSED", "Not recorded", "HTTP 401", "Not processed yet", "[run](https://x/p/demo/test-results/9)", "Unknown run", "Could not be fetched", "HTTP 403"} {
		if !strings.Contains(md, want) {
			t.Errorf("missing %q in:\n%s", want, md)
		}
	}
}

func TestNoRunsExplainsWhatToCheck(t *testing.T) {
	md := Markdown(nil, nil)

	if !strings.Contains(md, "No Orangebeard test run was recorded") || !strings.Contains(md, "ORANGEBEARD_RUN_INFO_FILE") {
		t.Errorf("md:\n%s", md)
	}
}

func TestUnreadableLinesAreMentioned(t *testing.T) {
	md := Markdown([]summary.Outcome{ready("PASSED", "unit", 1, 0, 0, "")}, []string{"line 3 is not a run info entry"})

	if !strings.Contains(md, "line 3 is not a run info entry") {
		t.Errorf("md:\n%s", md)
	}
}

func TestMarkdownInNamesAndDetailsCannotBreakTheTable(t *testing.T) {
	md := Markdown([]summary.Outcome{ready("PASSED", "a|b\n~~~\n# *c* [d](e)", 1, 0, 0, "")}, nil)

	if strings.Contains(md, "\n~~~") || strings.Contains(md, "a|b") {
		t.Errorf("not escaped:\n%s", md)
	}
	if !strings.Contains(md, `a\|b ~~~ # \*c\* \[d\]\(e\)`) {
		t.Errorf("unexpected escaping:\n%s", md)
	}
}

func TestDurations(t *testing.T) {
	for d, want := range map[time.Duration]string{5 * time.Second: "5s", 65 * time.Second: "1m 5s", 3725 * time.Second: "1h 2m 5s", -time.Second: "0s"} {
		if got := duration(d); got != want {
			t.Errorf("duration(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestTheSummaryStartsWithTheLogo(t *testing.T) {
	md := Markdown(nil, nil)

	want := `<img src="https://orangebeard.io/wp-content/uploads//2021/06/20210617_Logo_New_White.svg" alt="Orangebeard" height="32">` + "\n\n### Orangebeard test results"
	if !strings.HasPrefix(md, want) {
		t.Errorf("md:\n%s", md)
	}
}
