package platform

import (
	"context"
	"fmt"
	"io"

	"github.com/orangebeard-io/pipeline-summary/internal/summary"
)

// Stdout prints the summary: for CI systems without an adapter, and for trying the step out locally.
type Stdout struct{ Out io.Writer }

// Publish prints the markdown.
func (s Stdout) Publish(_ context.Context, markdown string, _ []summary.Outcome) error {
	_, err := fmt.Fprintln(s.Out, markdown)
	return err
}
