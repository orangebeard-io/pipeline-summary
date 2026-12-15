// Package gitlab publishes to the job log, to an annotations report and to one note on the merge request.
package gitlab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/orangebeard-io/pipeline-summary/internal/platform"
	"github.com/orangebeard-io/pipeline-summary/internal/summary"
)

// GitLab reads its context from the environment of a GitLab CI job.
type GitLab struct {
	Env     func(string) string
	Token   string
	Comment bool
	Key     string
	// AnnotationsFile is the report for `artifacts:reports:annotations`.
	AnnotationsFile string
	Log             io.Writer
	HTTP            *http.Client
}

// Publish logs the summary and writes the annotations first, so a note that cannot be made never costs them.
func (g *GitLab) Publish(ctx context.Context, markdown string, outcomes []summary.Outcome) error {
	var errs []error
	fmt.Fprintln(g.Log, markdown)
	if err := g.writeAnnotations(outcomes); err != nil {
		errs = append(errs, fmt.Errorf("the annotations report could not be written: %w", err))
	}
	if g.Comment {
		if err := g.comment(ctx, markdown); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

type annotation struct {
	ExternalLink struct {
		Label string `json:"label"`
		URL   string `json:"url"`
	} `json:"external_link"`
}

func (g *GitLab) writeAnnotations(outcomes []summary.Outcome) error {
	if g.AnnotationsFile == "" {
		return nil
	}
	var list []annotation
	for _, o := range outcomes {
		url, label := o.Entry.URL, "Orangebeard test run"
		if o.State == summary.Ready && o.Summary != nil {
			if o.Summary.URL != "" {
				url = o.Summary.URL
			}
			label = fmt.Sprintf("Orangebeard: %s (%s)", o.Summary.TestSetName, o.Summary.Status)
		}
		if url == "" {
			continue
		}
		var a annotation
		a.ExternalLink.Label, a.ExternalLink.URL = label, url
		list = append(list, a)
	}
	// GitLab rejects an annotations report with an empty list, so with nothing to link there is no report.
	if len(list) == 0 {
		return removeIfExists(g.AnnotationsFile)
	}
	data, err := json.Marshal(map[string][]annotation{"orangebeard": list})
	if err != nil {
		return err
	}
	return os.WriteFile(g.AnnotationsFile, data, 0o644)
}

func (g *GitLab) comment(ctx context.Context, markdown string) error {
	iid := g.Env("CI_MERGE_REQUEST_IID")
	if iid == "" {
		return nil
	}
	api := strings.TrimRight(g.Env("CI_API_V4_URL"), "/")
	notes := fmt.Sprintf("%s/projects/%s/merge_requests/%s/notes", api, g.Env("CI_PROJECT_ID"), iid)
	body := platform.Body(g.Key, markdown)

	existing, err := g.findNote(ctx, notes+"?per_page=100&page=1", notes)
	if err != nil {
		return err
	}
	if existing != 0 {
		return g.send(ctx, http.MethodPut, fmt.Sprintf("%s/%d", notes, existing), body)
	}
	return g.send(ctx, http.MethodPost, notes, body)
}

func (g *GitLab) findNote(ctx context.Context, first, notes string) (int64, error) {
	next := first
	for pages := 0; next != "" && pages < 50; pages++ {
		response, err := g.do(ctx, http.MethodGet, next, nil)
		if err != nil {
			return 0, err
		}
		var list []struct {
			ID   int64  `json:"id"`
			Body string `json:"body"`
		}
		err = json.NewDecoder(response.Body).Decode(&list)
		nextPage := response.Header.Get("X-Next-Page")
		response.Body.Close()
		if err != nil {
			return 0, errors.New("the merge request notes could not be read")
		}
		for _, n := range list {
			if platform.IsOurs(g.Key, n.Body) {
				return n.ID, nil
			}
		}
		next = ""
		if nextPage != "" {
			next = notes + "?per_page=100&page=" + nextPage
		}
	}
	return 0, nil
}

func (g *GitLab) send(ctx context.Context, method, url, body string) error {
	payload, _ := json.Marshal(map[string]string{"body": body})
	response, err := g.do(ctx, method, url, payload)
	if err != nil {
		return err
	}
	response.Body.Close()
	return nil
}

// do makes a request and turns every non-2xx answer into an error that never holds a token or a response body.
func (g *GitLab) do(ctx context.Context, method, url string, payload []byte) (*http.Response, error) {
	var reader io.Reader
	if payload != nil {
		reader = bytes.NewReader(payload)
	}
	request, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return nil, errors.New("the GitLab address is invalid")
	}
	usingJobToken := g.Token == ""
	if usingJobToken {
		request.Header.Set("JOB-TOKEN", g.Env("CI_JOB_TOKEN"))
	} else {
		request.Header.Set("PRIVATE-TOKEN", g.Token)
	}
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	client := g.HTTP
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, errors.New("GitLab could not be reached")
	}
	if response.StatusCode/100 != 2 {
		response.Body.Close()
		hint := ""
		if usingJobToken && (response.StatusCode == 401 || response.StatusCode == 403) {
			hint = ": the job token may not comment, pass a project access token with the api scope as gitlab-token to get the merge request comment"
		}
		return nil, fmt.Errorf("GitLab answered HTTP %d for %s%s", response.StatusCode, method, hint)
	}
	return response, nil
}

func removeIfExists(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
