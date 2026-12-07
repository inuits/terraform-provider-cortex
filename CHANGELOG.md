# Unreleased

- Import support for `cortex_rules` (`<group name>/<namespace>/<tenant ID>`) and `cortex_alertmanager` (`alertmanager<tenant ID>`).
- Requests to Cortex are retried at most 3 times on network errors and HTTP 429/500/502/503/504, with exponential backoff and `Retry-After` support.
- Debug mode: start the provider with `-debug` to attach a debugger such as Delve.
- `grafana/cortex-tools` (archived) replaced by a small built-in HTTP client: 117 instead of 728 Go modules, no more `replace` directives in go.mod.
- `cortex_rules`: `content` is checked at plan time and must contain a `name`. It is sent to Cortex unchanged, so fields such as `query_offset` are no longer dropped.
- `cortex_rules`: changes to `limit`, `query_offset` and `keep_firing_for` are now detected; durations are compared by value (`60m` equals `1h`).
- Requests send a `terraform-provider-cortex/<version>` User-Agent.

# v1.0.0 - 2026-12-07

- Provider is published again as `inuits/cortex`; Go module path is `github.com/inuits/terraform-provider-cortex`.
- Fix: rule groups and Alertmanager configs deleted outside Terraform no longer fail with "requested resource not found"; they are removed from state and recreated on the next apply. Deleting a resource that is already gone succeeds. #18
- Fix: changing the `name` in `cortex_rules.content` now replaces the rule group instead of leaving the old group behind in Cortex.
- Docs: tenant ID header is `X-Scope-OrgID` (was documented as `X-Org-ScopeID`).

# v0.0.7 - 2026-04-01

- Docker-based dev/test runs on Cortex v1.20.1 (blocks storage); config and compose updated accordingly.
- Terraform Plugin SDK and cortex-tools upgraded; direct Prometheus dependency removed (replace directives in go.mod).
- Go 1.26; Makefile and GoReleaser aligned (release flags, OS/arch matrix, version/commit ldflags); releases built only for Terraform-supported OS/arch, including darwin/arm64.
- Alertmanager config marked sensitive; YAML rule handling normalised for consistent state/diff.

# v0.0.2 - 2020-02-03

- Improve logging. #6

# v0.0.2 - 2020-02-03

- Add examples to the documentation

# v0.0.1 - 2020-02-03

- Initial release
