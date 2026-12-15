// Package runinfo reads the run info file the Orangebeard clients append to: one JSON object per line.
package runinfo

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// Entry is one line of the run info file.
type Entry struct {
	TestRunUUIDValue *string `json:"testRunUUID"`
	TestRunID        int64   `json:"testRunId"`
	Status           string  `json:"status"`
	URL              string  `json:"url"`
	Project          string  `json:"project"`
	Endpoint         string  `json:"endpoint"`
	Reason           string  `json:"reason"`
}

// UUID is the test run UUID, or "" when the client could not start the run.
func (e Entry) UUID() string {
	if e.TestRunUUIDValue == nil {
		return ""
	}
	return *e.TestRunUUIDValue
}

// Parse reads every usable line. A line that cannot be read is reported in problems and skipped: one bad line must
// never hide the other runs.
func Parse(r io.Reader) (entries []Entry, problems []string) {
	reader := bufio.NewReader(r)
	for lineNumber := 1; ; lineNumber++ {
		line, err := reader.ReadString('\n')
		if text := strings.TrimSpace(line); text != "" {
			var entry Entry
			if jsonErr := json.Unmarshal([]byte(text), &entry); jsonErr != nil {
				problems = append(problems, fmt.Sprintf("line %d is not a run info entry", lineNumber))
			} else {
				entries = append(entries, entry)
			}
		}
		if err != nil {
			return entries, problems
		}
	}
}
