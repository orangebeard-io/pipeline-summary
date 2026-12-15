// Package azure publishes to the summary tab of an Azure DevOps pipeline run and to one thread on the pull request.
package azure

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/orangebeard-io/pipeline-summary/internal/platform"
	"github.com/orangebeard-io/pipeline-summary/internal/summary"
)

// Azure reads its context from the environment of an Azure Pipelines step.
type Azure struct {
	Env     func(string) string
	Token   string
	Comment bool
	Key     string
	Log     io.Writer
	HTTP    *http.Client
}

// Publish uploads the summary first, so a comment that cannot be made never costs it.
func (a *Azure) Publish(ctx context.Context, markdown string, _ []summary.Outcome) error {
	var errs []error
	dir := a.Env("AGENT_TEMPDIRECTORY")
	if dir == "" {
		dir = os.TempDir()
	}
	file := filepath.Join(dir, "orangebeard-summary.md")
	if err := os.WriteFile(file, []byte(markdown), 0o644); err != nil {
		errs = append(errs, fmt.Errorf("the summary could not be written: %w", err))
	} else {
		fmt.Fprintf(a.Log, "##vso[task.uploadsummary]%s\n", file)
	}
	if a.Comment {
		if err := a.comment(ctx, markdown); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

type thread struct {
	ID       int64 `json:"id"`
	Comments []struct {
		ID      int64  `json:"id"`
		Content string `json:"content"`
	} `json:"comments"`
}

func (a *Azure) comment(ctx context.Context, markdown string) error {
	pr := a.Env("SYSTEM_PULLREQUEST_PULLREQUESTID")
	if pr == "" {
		return nil
	}
	if a.Token == "" {
		return errors.New("no access token was given, so the pull request comment was skipped (map System.AccessToken to SYSTEM_ACCESSTOKEN)")
	}
	base := fmt.Sprintf("%s/%s/_apis/git/repositories/%s/pullRequests/%s/threads",
		strings.TrimRight(a.Env("SYSTEM_COLLECTIONURI"), "/"), url.PathEscape(a.Env("SYSTEM_TEAMPROJECT")), url.PathEscape(a.Env("BUILD_REPOSITORY_ID")), url.PathEscape(pr))
	content := platform.Body(a.Key, markdown)

	response, err := a.do(ctx, http.MethodGet, base+"?api-version=7.1", nil)
	if err != nil {
		return err
	}
	var list struct {
		Value []thread `json:"value"`
	}
	err = json.NewDecoder(response.Body).Decode(&list)
	response.Body.Close()
	if err != nil {
		return errors.New("the pull request threads could not be read")
	}
	for _, th := range list.Value {
		if len(th.Comments) > 0 && platform.IsOurs(a.Key, th.Comments[0].Content) {
			return a.send(ctx, http.MethodPatch, fmt.Sprintf("%s/%d/comments/%d?api-version=7.1", base, th.ID, th.Comments[0].ID), map[string]any{"content": content})
		}
	}
	return a.send(ctx, http.MethodPost, base+"?api-version=7.1", map[string]any{
		"comments": []map[string]any{{"parentCommentId": 0, "content": content, "commentType": 1}},
		"status":   1,
	})
}

func (a *Azure) send(ctx context.Context, method, url string, body any) error {
	payload, _ := json.Marshal(body)
	response, err := a.do(ctx, method, url, payload)
	if err != nil {
		return err
	}
	response.Body.Close()
	return nil
}

// do makes a request and turns every non-2xx answer into an error that never holds the token or a response body.
func (a *Azure) do(ctx context.Context, method, url string, payload []byte) (*http.Response, error) {
	var reader io.Reader
	if payload != nil {
		reader = bytes.NewReader(payload)
	}
	request, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return nil, errors.New("the Azure DevOps address is invalid")
	}
	request.Header.Set("Authorization", "Bearer "+a.Token)
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	client := a.HTTP
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, errors.New("Azure DevOps could not be reached")
	}
	if response.StatusCode/100 != 2 {
		response.Body.Close()
		hint := ""
		if response.StatusCode == 401 || response.StatusCode == 403 {
			hint = ": the build service needs the Contribute to pull requests permission"
		}
		return nil, fmt.Errorf("Azure DevOps answered HTTP %d for %s%s", response.StatusCode, method, hint)
	}
	return response, nil
}
