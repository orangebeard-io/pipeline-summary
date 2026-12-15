// Package platform publishes the summary where the pipeline's users look: the pipeline's own summary page and, on a pull
// or merge request, one comment that is updated on every run.
package platform

import (
	"context"
	"strings"

	"github.com/orangebeard-io/pipeline-summary/internal/summary"
)

// Marker starts every comment this tool writes, so a later run finds it and updates it. A key tells apart several
// summary steps in one pipeline.
func Marker(key string) string {
	if key == "" {
		return "<!-- orangebeard-pipeline-summary -->"
	}
	return "<!-- orangebeard-pipeline-summary:" + key + " -->"
}

// Body is the text of a comment: the marker, then the summary.
func Body(key, markdown string) string {
	return Marker(key) + "\n" + markdown
}

// IsOurs says whether a comment body was written by this tool for this key.
func IsOurs(key, body string) bool {
	first, _, _ := strings.Cut(body, "\n")
	return strings.TrimSpace(first) == Marker(key)
}

// Publisher publishes one rendered summary.
type Publisher interface {
	Publish(ctx context.Context, markdown string, outcomes []summary.Outcome) error
}
