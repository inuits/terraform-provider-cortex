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
