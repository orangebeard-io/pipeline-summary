// Package app runs one pipeline summary step: read the run info file, fetch the summaries, publish them.
package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/orangebeard-io/pipeline-summary/internal/platform"
	"github.com/orangebeard-io/pipeline-summary/internal/render"
	"github.com/orangebeard-io/pipeline-summary/internal/runinfo"
	"github.com/orangebeard-io/pipeline-summary/internal/summary"
)

// Config is what one step needs.
type Config struct {
	RunInfoFile string
	Token       string
	// Timeout is how long to wait for each run to be processed.
	Timeout time.Duration
}

// Run does the whole step and returns the process exit code. Reporting never fails a pipeline: every problem is
// shown in the summary or logged, and the code is 0.
func Run(ctx context.Context, cfg Config, publisher platform.Publisher, log io.Writer) int {
	redact := func(s string) string {
		if cfg.Token == "" {
			return s
		}
		return strings.ReplaceAll(s, cfg.Token, "***")
	}
	logf := func(format string, args ...any) { fmt.Fprintln(log, redact(fmt.Sprintf(format, args...))) }

	entries, problems := readEntries(cfg.RunInfoFile, logf)
	outcomes := fetchAll(ctx, cfg, entries)
	markdown := render.Markdown(outcomes, problems)

	if err := publisher.Publish(ctx, markdown, outcomes); err != nil {
		logf("Orangebeard pipeline summary: the summary could not be published: %v", err)
	}
	return 0
}

func readEntries(path string, logf func(string, ...any)) ([]runinfo.Entry, []string) {
	file, err := os.Open(path)
	if err != nil {
		logf("Orangebeard pipeline summary: no run info file at %q (%v)", path, err)
		return nil, nil
	}
	defer file.Close()
	return runinfo.Parse(file)
}

// fetchAll asks for every run at once: each has its own deadline, so waiting for a slow one never costs the others.
func fetchAll(ctx context.Context, cfg Config, entries []runinfo.Entry) []summary.Outcome {
	client := summary.New(cfg.Token, cfg.Timeout)
	outcomes := make([]summary.Outcome, len(entries))
	var wg sync.WaitGroup
	for i, entry := range entries {
		wg.Add(1)
		go func(i int, entry runinfo.Entry) {
			defer wg.Done()
			if cfg.Token == "" && entry.Status != "NOT_STARTED" && entry.Status != "NOT_FOUND" {
				outcomes[i] = summary.Outcome{Entry: entry, State: summary.Failed, Detail: "no Orangebeard token was given to this step"}
				return
			}
			outcomes[i] = client.Fetch(ctx, entry)
		}(i, entry)
	}
	wg.Wait()
	return outcomes
}
