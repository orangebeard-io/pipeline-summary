package gitlab

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orangebeard-io/pipeline-summary/internal/summary"
)

type fake struct {
	notes    []map[string]any
	requests []string
	headers  []http.Header
	failWith int
	server   *httptest.Server
}

func newFake(t *testing.T) *fake {
	f := &fake{}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.requests = append(f.requests, r.Method+" "+r.URL.Path)
		f.headers = append(f.headers, r.Header.Clone())
		if f.failWith != 0 {
			w.WriteHeader(f.failWith)
			return
		}
		const base = "/api/v4/projects/55/merge_requests/9/notes"
		switch {
		case r.Method == "GET" && r.URL.Path == base:
			// one note per page: the next page is announced in X-Next-Page
			page := r.URL.Query().Get("page")
			index := 0
			if page == "2" {
				index = 1
			}
			if page != "2" && len(f.notes) > 1 {
				w.Header().Set("X-Next-Page", "2")
			}
			if index < len(f.notes) {
				json.NewEncoder(w).Encode(f.notes[index : index+1])
			} else {
				w.Write([]byte("[]"))
			}
		case r.Method == "POST" && r.URL.Path == base:
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			f.notes = append(f.notes, map[string]any{"id": float64(10 + len(f.notes)), "body": body["body"]})
			w.WriteHeader(201)
		case r.Method == "PUT" && strings.HasPrefix(r.URL.Path, base+"/"):
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			for _, n := range f.notes {
				if r.URL.Path == fmt.Sprintf("%s/%d", base, int(n["id"].(float64))) {
					n["body"] = body["body"]
				}
			}
		default:
			io.Copy(io.Discard, r.Body)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fake) gitlab(t *testing.T, mr string, token string) (*GitLab, string, *strings.Builder) {
	annotations := filepath.Join(t.TempDir(), "annotations.json")
	env := map[string]string{"CI_API_V4_URL": f.server.URL + "/api/v4", "CI_PROJECT_ID": "55", "CI_MERGE_REQUEST_IID": mr, "CI_JOB_TOKEN": "job-token"}
	log := &strings.Builder{}
	return &GitLab{Env: func(k string) string { return env[k] }, Token: token, Comment: true, AnnotationsFile: annotations, Log: log}, annotations, log
}

func ready(id int64, url string) summary.Outcome {
	return summary.Outcome{State: summary.Ready, Summary: &summary.Summary{TestRunID: id, TestSetName: "set", Status: "PASSED", URL: url}}
}

func TestTheSummaryIsLoggedAndEveryRunBecomesAnAnnotationLink(t *testing.T) {
	api := newFake(t)
	g, annotations, log := api.gitlab(t, "", "")

	err := g.Publish(context.Background(), "### results\n", []summary.Outcome{ready(7, "https://o/p/x/test-results/7"), {State: summary.NotRecorded}})

	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), "### results") {
		t.Errorf("log = %q", log.String())
	}
	data, _ := os.ReadFile(annotations)
	var report map[string][]struct {
		ExternalLink struct{ Label, URL string } `json:"external_link"`
	}
	if json.Unmarshal(data, &report) != nil || len(report["orangebeard"]) != 1 || report["orangebeard"][0].ExternalLink.URL != "https://o/p/x/test-results/7" {
		t.Errorf("annotations = %s", data)
	}
	if len(api.requests) != 0 {
		t.Errorf("no merge request: %v", api.requests)
	}
}

func TestAMergeRequestGetsOneCommentThatIsUpdatedAcrossPages(t *testing.T) {
	api := newFake(t)
	api.notes = []map[string]any{{"id": float64(1), "body": "someone else"}, {"id": float64(2), "body": "<!-- orangebeard-pipeline-summary -->\nold"}}
	g, _, _ := api.gitlab(t, "9", "project-token")

	if err := g.Publish(context.Background(), "new\n", nil); err != nil {
		t.Fatal(err)
	}

	if len(api.notes) != 2 || !strings.Contains(api.notes[1]["body"].(string), "new") || api.notes[0]["body"] != "someone else" {
		t.Errorf("notes = %v", api.notes)
	}
	if api.headers[0].Get("PRIVATE-TOKEN") != "project-token" || api.headers[0].Get("JOB-TOKEN") != "" {
		t.Errorf("headers = %v", api.headers[0])
	}
}

func TestWithoutAnyNoteExistingANewOneIsCreated(t *testing.T) {
	api := newFake(t)
	g, _, _ := api.gitlab(t, "9", "project-token")

	g.Publish(context.Background(), "first\n", nil)

	if len(api.notes) != 1 {
		t.Errorf("notes = %v", api.notes)
	}
}

func TestTheJobTokenIsTriedWhenNoOtherTokenIsGivenAndItsRefusalIsExplained(t *testing.T) {
	api := newFake(t)
	api.failWith = 403
	g, annotations, _ := api.gitlab(t, "9", "")

	err := g.Publish(context.Background(), "x\n", []summary.Outcome{ready(1, "https://o/1")})

	if api.headers[0].Get("JOB-TOKEN") != "job-token" {
		t.Errorf("headers = %v", api.headers[0])
	}
	if err == nil || !strings.Contains(err.Error(), "project access token") || strings.Contains(err.Error(), "job-token") {
		t.Errorf("err = %v", err)
	}
	if _, statErr := os.Stat(annotations); statErr != nil {
		t.Errorf("the annotations must be written before the comment is tried")
	}
}

func TestNoLinksMeansNoAnnotationsFileBecauseGitLabRejectsAnEmptyList(t *testing.T) {
	api := newFake(t)
	g, annotations, _ := api.gitlab(t, "", "")
	os.WriteFile(annotations, []byte("stale"), 0o600)

	err := g.Publish(context.Background(), "x\n", []summary.Outcome{{State: summary.NotRecorded}})

	if err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(annotations); !os.IsNotExist(statErr) {
		t.Errorf("the annotations file must not exist when there is nothing to link")
	}
}
