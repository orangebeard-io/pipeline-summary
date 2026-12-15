package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func noEnv(string) string { return "" }

func TestBadArgumentsAreTheOnlyThingThatFails(t *testing.T) {
	var out, errOut bytes.Buffer

	if code := run([]string{"--nonsense"}, noEnv, &out, &errOut); code != 2 {
		t.Errorf("unknown flag: code %d", code)
	}
	if code := run(nil, noEnv, &out, &errOut); code != 2 {
		t.Errorf("no file: code %d", code)
	}
	if code := run([]string{"--run-info-file", "x", "--platform", "teamcity"}, noEnv, &out, &errOut); code != 2 {
		t.Errorf("unknown platform: code %d", code)
	}
}

func TestEverythingElseExitsZeroAndPrintsTheSummary(t *testing.T) {
	var out, errOut bytes.Buffer
	missing := filepath.Join(t.TempDir(), "nope")

	code := run([]string{"--run-info-file", missing, "--platform", "none"}, noEnv, &out, &errOut)

	if code != 0 || !strings.Contains(out.String(), "No Orangebeard test run was recorded") {
		t.Errorf("code=%d out=%q", code, out.String())
	}
}

func TestTheFileAndTokenComeFromTheEnvironment(t *testing.T) {
	file := filepath.Join(t.TempDir(), "run-info.jsonl")
	os.WriteFile(file, []byte(`{"status":"NOT_STARTED","testRunUUID":null,"project":"p","reason":"HTTP 401"}`+"\n"), 0o600)
	env := func(k string) string { return map[string]string{"ORANGEBEARD_RUN_INFO_FILE": file}[k] }
	var out, errOut bytes.Buffer

	run([]string{"--platform", "none"}, env, &out, &errOut)

	if !strings.Contains(out.String(), "HTTP 401") {
		t.Errorf("out=%q", out.String())
	}
}

func TestPlatformIsDetected(t *testing.T) {
	if got := detect(func(k string) string { return map[string]string{"GITHUB_ACTIONS": "true"}[k] }); got != "github" {
		t.Errorf("got %q", got)
	}
	if got := detect(func(k string) string { return map[string]string{"GITLAB_CI": "true"}[k] }); got != "gitlab" {
		t.Errorf("got %q", got)
	}
	if got := detect(func(k string) string { return map[string]string{"TF_BUILD": "True"}[k] }); got != "azure" {
		t.Errorf("got %q", got)
	}
	if got := detect(noEnv); got != "none" {
		t.Errorf("got %q", got)
	}
}
