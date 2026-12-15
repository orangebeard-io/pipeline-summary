package runinfo

import (
	"strings"
	"testing"
)

func TestParseReadsOneEntryPerLine(t *testing.T) {
	in := `{"testRunUUID":"6f1c","testRunId":1234,"status":"ACCEPTED","url":"https://app.orangebeard.io/acme/p/my%20project/test-results/1234","project":"my project","endpoint":"https://app.orangebeard.io/acme"}
{"testRunUUID":null,"status":"NOT_STARTED","project":"p","endpoint":"https://app.orangebeard.io/acme","reason":"HTTP 401"}
`
	entries, problems := Parse(strings.NewReader(in))

	if len(problems) != 0 || len(entries) != 2 {
		t.Fatalf("entries=%d problems=%v", len(entries), problems)
	}
	first := entries[0]
	if first.UUID() != "6f1c" || first.TestRunID != 1234 || first.Status != "ACCEPTED" || first.Project != "my project" {
		t.Errorf("first = %+v", first)
	}
	second := entries[1]
	if second.UUID() != "" || second.Status != "NOT_STARTED" || second.Reason != "HTTP 401" {
		t.Errorf("second = %+v", second)
	}
}

func TestParseSkipsBlankLinesAndReportsMalformedOnes(t *testing.T) {
	in := "\n{\"status\":\"ACCEPTED\",\"testRunUUID\":\"a\"}\n   \nnot json\n[1]\n{\"status\":\"QUEUED\",\"testRunUUID\":\"b\"}\n"

	entries, problems := Parse(strings.NewReader(in))

	if len(entries) != 2 {
		t.Fatalf("entries = %d", len(entries))
	}
	if len(problems) != 2 || !strings.Contains(problems[0], "line 4") || !strings.Contains(problems[1], "line 5") {
		t.Errorf("problems = %v", problems)
	}
}

func TestParseIgnoresUnknownFields(t *testing.T) {
	entries, problems := Parse(strings.NewReader(`{"status":"ACCEPTED","testRunUUID":"a","somethingNew":{"x":1}}`))

	if len(problems) != 0 || len(entries) != 1 {
		t.Fatalf("entries=%d problems=%v", len(entries), problems)
	}
}

func TestParseOfNothingIsNothing(t *testing.T) {
	entries, problems := Parse(strings.NewReader(""))

	if len(entries) != 0 || len(problems) != 0 {
		t.Errorf("entries=%d problems=%v", len(entries), problems)
	}
}

func TestParseHandlesVeryLongLines(t *testing.T) {
	long := `{"status":"NOT_STARTED","testRunUUID":null,"reason":"` + strings.Repeat("x", 200000) + `"}`

	entries, problems := Parse(strings.NewReader(long + "\n"))

	if len(entries) != 1 || len(problems) != 0 {
		t.Errorf("entries=%d problems=%v", len(entries), problems)
	}
}
