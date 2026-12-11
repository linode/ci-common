# ci-common

`ci-common` is the shared home for GitHub Actions automation used across Linode's
open-source projects. The goal is to maintain common CI, build, and release
practices in one place instead of duplicating them in every repository.

## Workflows

| Workflow | Purpose | Caller requirements |
| --- | --- | --- |
| `actionlint.yml` | Lints GitHub Actions workflow files and reports findings as a check. | Grant `contents: read` and `checks: write` to `GITHUB_TOKEN`. |
| `build-push.yml` | Builds and publishes a container image with `ko`. | Runs only for protected refs. Pass `image-version`, `ko-docker-repo`, and `dockerhub-username`; call with `secrets: inherit` to pass `DOCKERHUB_OIDC_CONNECTIONID`; grant `contents: read`, `actions: read`, and `id-token: write`; provide a `mise run ko-publish` task. |
| `go-analyze.yml` | Runs Go linting, Chainsaw linting, nilcheck, and vulnerability checks. | Requires the corresponding `mise` tasks: `lint`, `chainsaw-lint`, `nilcheck`, and `vulncheck`. |
| `pr-labeler.yml` | Automatically labels pull requests using Release Drafter's autolabeler. | Call with `secrets: inherit`; grant `pull-requests: write` to `GITHUB_TOKEN`. |
| `ci.yml` | Runs the test suite and attempts to upload `coverage.out` to Codecov; upload failures do not fail the job. | Pass `codecov-slug`; call with `secrets: inherit` to pass `CODECOV_TOKEN`; provide a `mise run test` task that generates `coverage.out`; grant `contents: read`, `pull-requests: read`, and `actions: read` to `GITHUB_TOKEN`. |
| `release-drafter.yml` | Updates the draft release from merged pull requests. | Requires a Release Drafter configuration in the consuming repository; call with `secrets: inherit`; grant `contents: write` plus `pull-requests: write` to `GITHUB_TOKEN`. |

Reusable workflows cannot elevate the caller's `GITHUB_TOKEN` permissions.
Grant the listed permissions in the calling workflow; where a workflow also
declares read permissions, the caller must allow those scopes as well.
`build-push.yml`, `ci.yml`, `pr-labeler.yml`, and `release-drafter.yml` use
caller secrets and should be called with `secrets: inherit` from a repository
in the same organization.

These workflows use pinned third-party action revisions and the
`step-security/harden-runner` action to restrict or audit runner network access.
Workflows may also rely on repository-specific configuration, secrets, and
`mise` tasks; review those requirements before adopting one.

## Workflow Use

Another repository can reference a workflow from a job. For
example:

```yaml
jobs:
  go-analyze:
    uses: linode/ci-common/.github/workflows/go-analyze.yml@<ref>
```
Replace `<ref>` with a reviewed release tag or commit SHA. Keep any
repository-specific configuration and `mise` tasks in the consuming repository
unless the shared workflow explicitly provides them.
