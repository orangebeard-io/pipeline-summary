package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type fakeAPI struct {
	mu       sync.Mutex
	comments []map[string]any // id, body
	requests []string
	failPost int
	server   *httptest.Server
}

func newFakeAPI(t *testing.T) *fakeAPI {
	f := &fakeAPI{}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.requests = append(f.requests, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("Authorization") != "Bearer gh-token" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/repos/acme/app/issues/12/comments"):
			// two pages of one comment each, to prove the paging is followed
			page := r.URL.Query().Get("page")
			if page == "" || page == "1" {
				if len(f.comments) > 1 {
					w.Header().Set("Link", fmt.Sprintf(`<%s/repos/acme/app/issues/12/comments?per_page=100&page=2>; rel="next"`, f.server.URL))
				}
				json.NewEncoder(w).Encode(f.comments[:min(1, len(f.comments))])
			} else {
				json.NewEncoder(w).Encode(f.comments[1:])
			}
		case r.Method == "POST" && r.URL.Path == "/repos/acme/app/issues/12/comments":
			if f.failPost != 0 {
				w.WriteHeader(f.failPost)
				return
			}
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			f.comments = append(f.comments, map[string]any{"id": float64(100 + len(f.comments)), "body": body["body"]})
			w.WriteHeader(201)
		case r.Method == "PATCH" && strings.HasPrefix(r.URL.Path, "/repos/acme/app/issues/comments/"):
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			for _, c := range f.comments {
				if r.URL.Path == fmt.Sprintf("/repos/acme/app/issues/comments/%d", int(c["id"].(float64))) {
					c["body"] = body["body"]
				}
			}
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

func prEvent(t *testing.T) string {
	path := filepath.Join(t.TempDir(), "event.json")
	os.WriteFile(path, []byte(`{"number":12,"pull_request":{"number":12}}`), 0o600)
	return path
}

func (f *fakeAPI) github(t *testing.T, eventName, eventPath string) (*GitHub, string) {
	summaryFile := filepath.Join(t.TempDir(), "summary.md")
	env := map[string]string{
		"GITHUB_STEP_SUMMARY": summaryFile, "GITHUB_EVENT_NAME": eventName, "GITHUB_EVENT_PATH": eventPath,
		"GITHUB_REPOSITORY": "acme/app", "GITHUB_API_URL": f.server.URL,
	}
	return &GitHub{Env: func(k string) string { return env[k] }, Token: "gh-token", Comment: true}, summaryFile
}

func TestTheSummaryIsAppendedToTheStepSummary(t *testing.T) {
	api := newFakeAPI(t)
	g, file := api.github(t, "push", "")
	os.WriteFile(file, []byte("earlier step\n"), 0o600)

	if err := g.Publish(context.Background(), "### results\n", nil); err != nil {
		t.Fatal(err)
	}

	got, _ := os.ReadFile(file)
	if string(got) != "earlier step\n### results\n\n" {
		t.Errorf("summary = %q", got)
	}
	if len(api.requests) != 0 {
		t.Errorf("a push needs no api calls: %v", api.requests)
	}
}

func TestAPullRequestGetsOneNewComment(t *testing.T) {
	api := newFakeAPI(t)
	g, _ := api.github(t, "pull_request", prEvent(t))

	if err := g.Publish(context.Background(), "### results\n", nil); err != nil {
		t.Fatal(err)
	}

	if len(api.comments) != 1 || !strings.HasPrefix(api.comments[0]["body"].(string), "<!-- orangebeard-pipeline-summary -->\n### results") {
		t.Errorf("comments = %v", api.comments)
	}
}

func TestARerunUpdatesTheCommentInsteadOfAddingOne(t *testing.T) {
	api := newFakeAPI(t)
	g, _ := api.github(t, "pull_request", prEvent(t))
	g.Publish(context.Background(), "first\n", nil)

	g.Publish(context.Background(), "second\n", nil)

	if len(api.comments) != 1 || !strings.Contains(api.comments[0]["body"].(string), "second") {
		t.Errorf("comments = %v", api.comments)
	}
}

func TestTheCommentIsFoundOnALaterPageAndOtherCommentsAreLeftAlone(t *testing.T) {
	api := newFakeAPI(t)
	api.comments = []map[string]any{
		{"id": float64(1), "body": "someone else"},
		{"id": float64(2), "body": "<!-- orangebeard-pipeline-summary -->\nold"},
	}
	g, _ := api.github(t, "pull_request", prEvent(t))

	g.Publish(context.Background(), "new\n", nil)

	if len(api.comments) != 2 || api.comments[0]["body"] != "someone else" || !strings.Contains(api.comments[1]["body"].(string), "new") {
		t.Errorf("comments = %v", api.comments)
	}
}

func TestAnotherKeyHasItsOwnComment(t *testing.T) {
	api := newFakeAPI(t)
	g, _ := api.github(t, "pull_request", prEvent(t))
	g.Publish(context.Background(), "default\n", nil)
	g.Key = "integration"

	g.Publish(context.Background(), "integration\n", nil)

	if len(api.comments) != 2 {
		t.Errorf("comments = %v", api.comments)
	}
}

func TestACommentCanBeSwitchedOff(t *testing.T) {
	api := newFakeAPI(t)
	g, _ := api.github(t, "pull_request", prEvent(t))
	g.Comment = false

	g.Publish(context.Background(), "x\n", nil)

	if len(api.requests) != 0 {
		t.Errorf("requests = %v", api.requests)
	}
}

func TestAnUnwritableCommentStillLeavesTheStepSummaryAndReportsWhy(t *testing.T) {
	api := newFakeAPI(t)
	api.failPost = 403 // a pull request from a fork gets a read-only token
	g, file := api.github(t, "pull_request", prEvent(t))

	err := g.Publish(context.Background(), "### results\n", nil)

	got, _ := os.ReadFile(file)
	if !strings.Contains(string(got), "### results") {
		t.Errorf("summary = %q", got)
	}
	if err == nil || !strings.Contains(err.Error(), "403") || strings.Contains(err.Error(), "gh-token") {
		t.Errorf("err = %v", err)
	}
}

func TestWithoutATokenOnAPullRequestTheCommentIsSkippedWithAReason(t *testing.T) {
	api := newFakeAPI(t)
	g, file := api.github(t, "pull_request", prEvent(t))
	g.Token = ""

	err := g.Publish(context.Background(), "### results\n", nil)

	got, _ := os.ReadFile(file)
	if !strings.Contains(string(got), "### results") || err == nil || !strings.Contains(err.Error(), "token") {
		t.Errorf("summary=%q err=%v", got, err)
	}
}
