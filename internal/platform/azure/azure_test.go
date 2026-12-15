package azure

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fake struct {
	threads  []map[string]any
	requests []string
	failWith int
	server   *httptest.Server
}

const threadsPath = "/acme/My%20Project/_apis/git/repositories/repo-1/pullRequests/5/threads"

func newFake(t *testing.T) *fake {
	f := &fake{}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.requests = append(f.requests, r.Method+" "+r.URL.EscapedPath())
		if f.failWith != 0 {
			w.WriteHeader(f.failWith)
			return
		}
		if r.Header.Get("Authorization") != "Bearer sys-token" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.EscapedPath() == threadsPath:
			json.NewEncoder(w).Encode(map[string]any{"value": f.threads})
		case r.Method == "POST" && r.URL.EscapedPath() == threadsPath:
			var body struct {
				Comments []map[string]any `json:"comments"`
			}
			json.NewDecoder(r.Body).Decode(&body)
			f.threads = append(f.threads, map[string]any{"id": float64(len(f.threads) + 1), "comments": []map[string]any{{"id": float64(1), "content": body.Comments[0]["content"]}}})
			w.WriteHeader(200)
		case r.Method == "PATCH" && strings.HasPrefix(r.URL.EscapedPath(), threadsPath+"/"):
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			for _, th := range f.threads {
				if r.URL.EscapedPath() == fmt.Sprintf("%s/%d/comments/1", threadsPath, int(th["id"].(float64))) {
					th["comments"].([]map[string]any)[0]["content"] = body["content"]
				}
			}
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fake) azure(t *testing.T, pr string) (*Azure, string, *strings.Builder) {
	temp := t.TempDir()
	env := map[string]string{
		"SYSTEM_COLLECTIONURI": f.server.URL + "/acme/", "SYSTEM_TEAMPROJECT": "My Project", "BUILD_REPOSITORY_ID": "repo-1",
		"SYSTEM_PULLREQUEST_PULLREQUESTID": pr, "AGENT_TEMPDIRECTORY": temp,
	}
	log := &strings.Builder{}
	return &Azure{Env: func(k string) string { return env[k] }, Token: "sys-token", Comment: true, Log: log}, temp, log
}

func TestTheSummaryIsUploadedAsAPipelineSummary(t *testing.T) {
	api := newFake(t)
	a, temp, log := api.azure(t, "")

	if err := a.Publish(context.Background(), "### results\n", nil); err != nil {
		t.Fatal(err)
	}

	file := filepath.Join(temp, "orangebeard-summary.md")
	got, _ := os.ReadFile(file)
	if string(got) != "### results\n" {
		t.Errorf("file = %q", got)
	}
	if !strings.Contains(log.String(), "##vso[task.uploadsummary]"+file) {
		t.Errorf("log = %q", log.String())
	}
	if len(api.requests) != 0 {
		t.Errorf("a build without a pull request needs no api calls: %v", api.requests)
	}
}

func TestAPullRequestBuildGetsOneThreadThatIsUpdatedOnRerun(t *testing.T) {
	api := newFake(t)
	a, _, _ := api.azure(t, "5")
	api.threads = []map[string]any{{"id": float64(1), "comments": []map[string]any{{"id": float64(1), "content": "a reviewer"}}}}

	a.Publish(context.Background(), "first\n", nil)
	a.Publish(context.Background(), "second\n", nil)

	if len(api.threads) != 2 {
		t.Fatalf("threads = %v", api.threads)
	}
	ours := api.threads[1]["comments"].([]map[string]any)[0]["content"].(string)
	if !strings.HasPrefix(ours, "<!-- orangebeard-pipeline-summary -->\nsecond") {
		t.Errorf("content = %q", ours)
	}
	if api.threads[0]["comments"].([]map[string]any)[0]["content"] != "a reviewer" {
		t.Errorf("a foreign thread was changed: %v", api.threads[0])
	}
}

func TestARefusedCommentKeepsTheSummaryAndExplainsThePermission(t *testing.T) {
	api := newFake(t)
	api.failWith = 403
	a, temp, _ := api.azure(t, "5")

	err := a.Publish(context.Background(), "### results\n", nil)

	if _, statErr := os.Stat(filepath.Join(temp, "orangebeard-summary.md")); statErr != nil {
		t.Errorf("summary file missing")
	}
	if err == nil || !strings.Contains(err.Error(), "Contribute to pull requests") || strings.Contains(err.Error(), "sys-token") {
		t.Errorf("err = %v", err)
	}
}

func TestWithoutATokenTheCommentIsSkippedWithAReason(t *testing.T) {
	api := newFake(t)
	a, _, _ := api.azure(t, "5")
	a.Token = ""

	err := a.Publish(context.Background(), "x\n", nil)

	if err == nil || !strings.Contains(err.Error(), "token") || len(api.requests) != 0 {
		t.Errorf("err=%v requests=%v", err, api.requests)
	}
}
