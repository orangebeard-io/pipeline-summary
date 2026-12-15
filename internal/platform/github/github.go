// Package github publishes to the job summary of GitHub Actions and to one comment on the pull request.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/orangebeard-io/pipeline-summary/internal/platform"
	"github.com/orangebeard-io/pipeline-summary/internal/summary"
)

// GitHub reads its context from the environment GitHub Actions gives a step.
type GitHub struct {
	Env     func(string) string
	Token   string
	Comment bool
	Key     string
	HTTP    *http.Client
}

var nextLink = regexp.MustCompile(`<([^>]+)>;\s*rel="next"`)

// Publish writes the job summary first, so a comment that cannot be made never costs the summary.
func (g *GitHub) Publish(ctx context.Context, markdown string, _ []summary.Outcome) error {
	var errs []error
	if path := g.Env("GITHUB_STEP_SUMMARY"); path != "" {
		if err := appendTo(path, markdown+"\n"); err != nil {
			errs = append(errs, fmt.Errorf("the job summary could not be written: %w", err))
		}
	}
	if g.Comment {
		if err := g.comment(ctx, markdown); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func appendTo(path, text string) error {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = file.WriteString(text)
	return err
}

// pullRequestNumber is 0 when this run is not for a pull request.
func (g *GitHub) pullRequestNumber() int {
	switch g.Env("GITHUB_EVENT_NAME") {
	case "pull_request", "pull_request_target":
	default:
		return 0
	}
	data, err := os.ReadFile(g.Env("GITHUB_EVENT_PATH"))
	if err != nil {
		return 0
	}
	var event struct {
		Number      int `json:"number"`
		PullRequest struct {
			Number int `json:"number"`
		} `json:"pull_request"`
	}
	if json.Unmarshal(data, &event) != nil {
		return 0
	}
	if event.PullRequest.Number != 0 {
		return event.PullRequest.Number
	}
	return event.Number
}

func (g *GitHub) comment(ctx context.Context, markdown string) error {
	number := g.pullRequestNumber()
	if number == 0 {
		return nil
	}
	if g.Token == "" {
		return errors.New("no GitHub token was given, so the pull request comment was skipped (pass github-token with pull-requests: write)")
	}
	repo := g.Env("GITHUB_REPOSITORY")
	api := strings.TrimRight(g.Env("GITHUB_API_URL"), "/")
	if api == "" {
		api = "https://api.github.com"
	}
	body := platform.Body(g.Key, markdown)

	existing, err := g.findComment(ctx, fmt.Sprintf("%s/repos/%s/issues/%d/comments?per_page=100", api, repo, number))
	if err != nil {
		return err
	}
	if existing != 0 {
		return g.send(ctx, http.MethodPatch, fmt.Sprintf("%s/repos/%s/issues/comments/%d", api, repo, existing), body)
	}
	return g.send(ctx, http.MethodPost, fmt.Sprintf("%s/repos/%s/issues/%d/comments", api, repo, number), body)
}

func (g *GitHub) findComment(ctx context.Context, next string) (int64, error) {
	for pages := 0; next != "" && pages < 50; pages++ {
		response, err := g.do(ctx, http.MethodGet, next, nil)
		if err != nil {
			return 0, err
		}
		var comments []struct {
			ID   int64  `json:"id"`
			Body string `json:"body"`
		}
		err = json.NewDecoder(response.Body).Decode(&comments)
		link := response.Header.Get("Link")
		response.Body.Close()
		if err != nil {
			return 0, errors.New("the pull request comments could not be read")
		}
		for _, c := range comments {
			if platform.IsOurs(g.Key, c.Body) {
				return c.ID, nil
			}
		}
		next = ""
		if m := nextLink.FindStringSubmatch(link); m != nil {
			next = m[1]
		}
	}
	return 0, nil
}

func (g *GitHub) send(ctx context.Context, method, url, body string) error {
	payload, _ := json.Marshal(map[string]string{"body": body})
	response, err := g.do(ctx, method, url, payload)
	if err != nil {
		return err
	}
	response.Body.Close()
	return nil
}

// do makes a request and turns every non-2xx answer into an error that never holds the token or the response body.
func (g *GitHub) do(ctx context.Context, method, url string, payload []byte) (*http.Response, error) {
	var reader io.Reader
	if payload != nil {
		reader = bytes.NewReader(payload)
	}
	request, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return nil, errors.New("the GitHub address is invalid")
	}
	request.Header.Set("Authorization", "Bearer "+g.Token)
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	client := g.HTTP
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, errors.New("GitHub could not be reached")
	}
	if response.StatusCode/100 != 2 {
		response.Body.Close()
		return nil, fmt.Errorf("GitHub answered HTTP %d for %s", response.StatusCode, method)
	}
	return response, nil
}
