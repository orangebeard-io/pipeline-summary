// Command orangebeard-pipeline-summary shows the Orangebeard test runs of a pipeline: in the pipeline's own summary and
// in one comment on the pull or merge request. It never fails a pipeline because of reporting.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/orangebeard-io/pipeline-summary/internal/app"
	"github.com/orangebeard-io/pipeline-summary/internal/platform"
	"github.com/orangebeard-io/pipeline-summary/internal/platform/azure"
	"github.com/orangebeard-io/pipeline-summary/internal/platform/github"
	"github.com/orangebeard-io/pipeline-summary/internal/platform/gitlab"
)

var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

func run(args []string, env func(string) string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("orangebeard-pipeline-summary", flag.ContinueOnError)
	flags.SetOutput(stderr)
	platformName := flags.String("platform", "auto", "github, gitlab, azure or none; auto detects the CI system")
	file := flags.String("run-info-file", env("ORANGEBEARD_RUN_INFO_FILE"), "the run info file the Orangebeard clients wrote (default $ORANGEBEARD_RUN_INFO_FILE)")
	token := flags.String("token", env("ORANGEBEARD_TOKEN"), "personal access token with the LISTENER or DATA scope (default $ORANGEBEARD_TOKEN)")
	timeout := flags.Duration("timeout", 2*time.Minute, "how long to wait for each run to be processed")
	comment := flags.Bool("comment", true, "comment on the pull or merge request")
	key := flags.String("key", "", "tells apart several summary steps in one pipeline")
	platformToken := flags.String("platform-token", "", "token to comment with (default: the CI system's own)")
	annotations := flags.String("gitlab-annotations-file", "orangebeard-annotations.json", "GitLab: the file for artifacts:reports:annotations")
	showVersion := flags.Bool("version", false, "print the version")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *showVersion {
		fmt.Fprintln(stdout, version)
		return 0
	}
	if *file == "" {
		fmt.Fprintln(stderr, "no run info file: pass --run-info-file or set ORANGEBEARD_RUN_INFO_FILE")
		return 2
	}

	name := *platformName
	if name == "auto" {
		name = detect(env)
	}
	var publisher platform.Publisher
	switch name {
	case "github":
		t := *platformToken
		if t == "" {
			t = env("GITHUB_TOKEN")
		}
		publisher = &github.GitHub{Env: env, Token: t, Comment: *comment, Key: *key}
	case "gitlab":
		t := *platformToken
		if t == "" {
			t = env("GITLAB_TOKEN")
		}
		publisher = &gitlab.GitLab{Env: env, Token: t, Comment: *comment, Key: *key, AnnotationsFile: *annotations, Log: stdout}
	case "azure":
		t := *platformToken
		if t == "" {
			t = env("SYSTEM_ACCESSTOKEN")
		}
		publisher = &azure.Azure{Env: env, Token: t, Comment: *comment, Key: *key, Log: stdout}
	case "none":
		publisher = platform.Stdout{Out: stdout}
	default:
		fmt.Fprintf(stderr, "unknown platform %q\n", name)
		return 2
	}

	return app.Run(context.Background(), app.Config{RunInfoFile: *file, Token: *token, Timeout: *timeout}, publisher, stderr)
}

func detect(env func(string) string) string {
	if env("GITHUB_ACTIONS") == "true" {
		return "github"
	}
	if env("GITLAB_CI") == "true" {
		return "gitlab"
	}
	if env("TF_BUILD") == "True" {
		return "azure"
	}
	return "none"
}
