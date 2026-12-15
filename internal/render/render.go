// Package render turns the outcomes of the runs of a pipeline into one Markdown block.
package render

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/orangebeard-io/pipeline-summary/internal/summary"
)

// logo is the first line of every summary.
const logo = `<img src="https://orangebeard.io/wp-content/uploads//2021/06/20210617_Logo_New_White.svg" alt="Orangebeard" height="32">`

var (
	markdownCharacters = regexp.MustCompile("([\\\\|*_`\\[\\]()<>])")
	whitespace         = regexp.MustCompile(`\s+`)
)

// Markdown renders one table row per run. problems are lines of the run info file that could not be read.
func Markdown(outcomes []summary.Outcome, problems []string) string {
	var b strings.Builder
	b.WriteString(logo + "\n\n")
	b.WriteString("### Orangebeard test results\n\n")

	if len(outcomes) == 0 {
		b.WriteString("No Orangebeard test run was recorded in this pipeline. Check that the tests ran with a recent Orangebeard client and that `ORANGEBEARD_RUN_INFO_FILE` points to the file this step reads.\n")
	} else {
		b.WriteString("| Test set | Status | Passed | Failed | Skipped | Interrupted | Duration | Run |\n")
		b.WriteString("|---|---|---|---|---|---|---|---|\n")
		for _, o := range outcomes {
			b.WriteString(row(o))
		}
	}

	if len(problems) > 0 {
		b.WriteString("\nSome lines of the run info file could not be read:\n\n")
		for _, p := range problems {
			b.WriteString("- " + escape(p) + "\n")
		}
	}
	return b.String()
}

func row(o summary.Outcome) string {
	if o.State == summary.Ready {
		s := o.Summary
		return fmt.Sprintf("| %s | %s %s | %d | %d | %d | %d | %s | %s |\n",
			escape(s.TestSetName), icon(s.Status), escape(s.Status), s.Passed, s.Failed, s.Skipped, s.Interrupted, runDuration(s), link(s.TestRunID, s.URL))
	}
	var label string
	switch o.State {
	case summary.NotReady:
		label = "⚠️ Not processed yet"
	case summary.Unknown:
		label = "❓ Unknown run"
	case summary.NotRecorded:
		label = "⚠️ Not recorded"
	default:
		label = "❌ Could not be fetched"
	}
	name := o.Entry.Project
	if name == "" {
		name = "–"
	}
	runLink := "–"
	if o.Entry.URL != "" {
		runLink = "[run](" + o.Entry.URL + ")"
	}
	return fmt.Sprintf("| %s | %s: %s | – | – | – | – | – | %s |\n", escape(name), label, escape(o.Detail), runLink)
}

func link(id int64, url string) string {
	if url == "" {
		return fmt.Sprintf("#%d", id)
	}
	return fmt.Sprintf("[#%d](%s)", id, url)
}

func runDuration(s *summary.Summary) string {
	if s.StartTime == nil || s.EndTime == nil {
		return "–"
	}
	return duration(s.EndTime.Sub(*s.StartTime))
}

func duration(d time.Duration) string {
	total := int64(d.Seconds())
	if total < 0 {
		total = 0
	}
	h, m, s := total/3600, (total%3600)/60, total%60
	switch {
	case h > 0:
		return fmt.Sprintf("%dh %dm %ds", h, m, s)
	case m > 0:
		return fmt.Sprintf("%dm %ds", m, s)
	default:
		return fmt.Sprintf("%ds", s)
	}
}

func icon(status string) string {
	switch status {
	case "PASSED":
		return "✅"
	case "FAILED":
		return "❌"
	default:
		return "⚠️"
	}
}

// escape keeps text on one line and free of Markdown, so a test set name cannot break the table or open a code fence.
func escape(text string) string {
	text = whitespace.ReplaceAllString(strings.TrimSpace(text), " ")
	return markdownCharacters.ReplaceAllString(text, `\$1`)
}
