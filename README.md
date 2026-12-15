# Orangebeard pipeline summary

Shows the Orangebeard test runs of a pipeline: in the pipeline's own summary and in one comment on the pull or merge
request, updated on every run. It reads the run info file the Orangebeard clients write (`ORANGEBEARD_RUN_INFO_FILE`),
asks Orangebeard for the summary of each run, and publishes it.

It never fails a pipeline because of reporting. A missing file, a wrong token or an unreachable server shows up in the
summary, and the exit code stays 0. Only invalid arguments exit with 2.

Most users do not run this directly: use the wrapper for your CI system (GitHub Action, GitLab CI component or Azure
DevOps task). See the Orangebeard docs, "Pipeline summary".

## Usage

```
orangebeard-pipeline-summary --run-info-file run-info.jsonl --token $ORANGEBEARD_TOKEN
```

| Flag | Default | Meaning |
|---|---|---|
| `--run-info-file` | `$ORANGEBEARD_RUN_INFO_FILE` | The file the Orangebeard clients appended to. |
| `--token` | `$ORANGEBEARD_TOKEN` | Personal access token with the `LISTENER` or `DATA` scope, member of the project. |
| `--platform` | `auto` | `github`, `gitlab`, `azure` or `none` (prints the summary). `auto` detects the CI system. |
| `--timeout` | `2m` | How long to wait for each run to be processed. Runs are waited for in parallel. |
| `--comment` | `true` | Comment on the pull or merge request. |
| `--key` | | Tells apart several summary steps in one pipeline: each key has its own comment. |
| `--platform-token` | CI system's own | Token to comment with: `GITHUB_TOKEN`, `GITLAB_TOKEN` or `SYSTEM_ACCESSTOKEN`. |
| `--gitlab-annotations-file` | `orangebeard-annotations.json` | GitLab: the file for `artifacts:reports:annotations`. |

## What each platform gets

| | Pipeline summary | Pull or merge request comment |
|---|---|---|
| GitHub | Job summary (`$GITHUB_STEP_SUMMARY`) | Needs `pull-requests: write`. Not possible on pull requests from forks. |
| GitLab | Job log and an annotations report with a link per run | Needs a project access token with the `api` scope (`GITLAB_TOKEN`); `CI_JOB_TOKEN` cannot comment. |
| Azure DevOps | Pipeline summary tab | Needs `System.AccessToken` as `SYSTEM_ACCESSTOKEN` and the "Contribute to pull requests" permission for the build service. |

When the comment cannot be made, the summary is still published and the reason is logged.

## Development

```
go test ./...
```

Merging to `main` releases a new patch version (see `.github/workflows/release.yml`).
