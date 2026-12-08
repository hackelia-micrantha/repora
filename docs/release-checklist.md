# Release checklist

Status: Current

Use this checklist for reviewed immutable source tags and local package qualification. Historical GitHub Releases remain verifiable; new executable binary releases are no longer published. The v0.3.0 historical baseline is recorded in #218; each future source version needs its own controlling acceptance issue.

## 1. Scope and authority

- [ ] The release commit is on `main`.
- [ ] The intended tag is a new immutable semantic version matching `vMAJOR.MINOR.PATCH`.
- [ ] The release scope is stated explicitly, including which Unreleased capabilities become supported release surface.
- [ ] No unresolved P0 issue exists.
- [ ] Any unresolved P1 issue is explicitly accepted as non-blocking with rationale in the release issue.
- [ ] Current docs do not claim deferred capabilities are released or production-ready.
- [ ] Expanded ref scope, provider mutation, Anthesis runtime coupling, signing/provenance, hosted services, or other new authority require their own accepted implementation/release decision before inclusion.

A capability being merged on `main` is not by itself a release decision. The release issue/changelog define what the tagged version promises.

## 2. Validation and security

- [ ] Required CI is green on the exact release commit.
- [ ] The scheduled or manually dispatched deep-validation workflow is green on the release commit or has a documented equivalent run.
- [ ] `govulncheck` reports no reachable known vulnerability.
- [ ] CodeQL has no unresolved release-blocking high-confidence finding.
- [ ] Gitleaks reports no unreviewed secret finding.
- [ ] Dependency-license validation passes and the retained license inventory has been reviewed.
- [ ] Static analysis (`go vet` + pinned Staticcheck contract) passes.
- [ ] Applicable unit, integration, contract, and CLI E2E boundaries pass.
- [ ] Workflow policy confirms immutable action pins, explicit permissions, timeouts, and no unsafe `pull_request_target` execution.
- [ ] Package qualification is read-only and does not publish executable artifacts.
- [ ] Automated tag creation retains job-scoped `contents: write`; other jobs remain read-only by default.
- [ ] The actual compiled Linux/macOS/Windows release binaries and installed Nix package report patched Go 1.26.11 through build metadata; a green vulnerability scan under a different compiler does not satisfy this check.
- [ ] If Nix packaging changed, `nix flake check` and the packaged app/support-file smoke boundary pass on the reviewed revision.
- [ ] Packaged example configuration contains no credentials, tokens, private keys, or host-specific repository inventory.
- [ ] Runtime credentials and private operator configuration remain outside derivations and release assets.

Security suppressions require a repository-visible explanation identifying the tool, finding, evidence, scope, owner, and review trigger. Do not suppress a finding only to make CI green.

## 3. Compatibility and documentation

- [ ] `README.md`, `docs/architecture/current-system.md`, and `docs/plans/current.md` agree on current capability and limitations.
- [ ] Versioned schemas and migration documents match emitted contracts.
- [ ] `CHANGELOG.md` moves applicable Unreleased entries to `## [<version>] - YYYY-MM-DD`.
- [ ] Curated changelog records the source-tag scope.
- [ ] Installation, checksum verification, local reproduction, and rollback guidance remain accurate.
- [ ] Known limitations clearly state that checksums provide integrity, not publisher authentication.
- [ ] Cross-compiled targets are not described as natively tested.
- [ ] Managed-artifact, assessment, routing, Nix, or policy-design documentation is included/reconciled when that surface is part of the release scope.
- [ ] The checked-in `repoctl(1)` man page matches current CLI behavior closely enough for the release surface.
- [ ] `examples/repora.yaml` uses the current supported provider/path topology and remains safe to distribute publicly.

## 4. Package reproduction

From a clean checkout of the release commit:

```bash
export VERSION=vX.Y.Z
export COMMIT="$(git rev-parse HEAD)"
export SOURCE_DATE_EPOCH="$(git show -s --format=%ct HEAD)"
make release-package
cp dist/checksums.txt /tmp/repora-checksums.first.txt
make release-package
diff -u /tmp/repora-checksums.first.txt dist/checksums.txt
make release-verify
```

- [ ] Repeated packaging produces an identical checksum manifest.
- [ ] Every archive contains the expected binary, `README.md`, `LICENSE`, `share/man/man1/repoctl.1`, `share/repora/examples/repora.yaml`, and every checked-in public `schemas/*.schema.json` file.
- [ ] The Linux packaged binary passes the CLI smoke boundary.
- [ ] The embedded version and commit match the intended tag and release commit.
- [ ] Nix package output contains `bin/repoctl`, the Nix-compressed `share/man/man1/repoctl.1.gz`, `share/repora/examples/repora.yaml`, and public schemas when Nix is part of the release scope.

Manual validation without a qualification tag builds and verifies packages using development metadata. The tagged qualification path retains exact source identity checks; neither path uploads executable packages.

## 5. Installed-binary operator acceptance

- [ ] Independently verify a locally reproduced or authorized package's SHA-256 checksum and `repoctl --version` against the exact intended tag/commit.
- [ ] Using a real accessible non-secret canonical topology and no remote write, record `repoctl status -f`, `repoctl plan -f`, and `repoctl apply -f ... --dry-run` exit codes/results.
- [ ] Using packaged versioned fact/profile fixtures, record successful `repoctl posture converge` and `repoctl posture report --profile ... --facts ... --as-of YYYY-MM-DD`; explicit unknown/unavailable facts must remain visible.
- [ ] Using an isolated disposable directory, record `repoctl bootstrap init`, `inspect`, `plan`, and `apply` results. Local bootstrap fixture writes are not remote repository mutation.
- [ ] Preserve outcomes, exact package identity, fixture provenance and unsupported behavior on #218. Do not turn a partial or unavailable provider observation into a pass.

A release-validation run on a pull request, or a manually dispatched
**validation-only** run with blank `qualification_tag`, also executes the Linux
archive after `make release-verify` against one *fixed public* GitLab
canonical (`gitlab-org/gitlab-shell`) and GitHub mirror
(`gitlabhq/gitlab-shell`). The test performs only
`status --json`, `plan --artifact` and exact-plan
`apply --plan-file ... --dry-run --json`, using an isolated ephemeral
cache/home, HTTPS-only Git transport, no injected provider tokens or persisted
checkout credentials, and no `--force` or push. It records full command
output, stderr, exit codes and fixture/archive digests in the short-lived
`repoctl-public-mirror-smoke-<commit>` Actions artifact. Preserve those
results when reporting #218; the external repository pair can change between
runs. A transient GitLab/GitHub transport failure or behind/diverged state
must be reported honestly, never reclassified as a pass. This public
read-only test does not qualify the separate private/private pilot #221 or
prove the existence of a final published `v0.3.0` archive.

## 6. Immutable source tag and qualification

Use Actions → **create-release-tag** to create a new immutable semantic-version tag at an exact reviewed commit on main. It checks version format, ancestry, changelog and existing tag absence, and never force-updates a tag. No automatic release dispatch follows tag creation.

- [ ] Tag points to the exact reviewed source commit.
- [ ] Run the read-only release qualification at the existing tag, verifying its source and package identity without publishing executable assets.
- [ ] Preserve the tag if a qualification run fails.

## 7. Independent package verification

- [ ] Independently reproduce and verify package checksums, archive contents, man page, examples and schemas against exact tagged source.
- [ ] Extract and execute the Linux amd64 binary; confirm `repoctl --version` reports exact tag and commit.
- [ ] Run bounded local status/plan/dry-run and record exact package and workflow identity in the controlling issue.
- [ ] Historical public release verification records remain intact.

## 8. Failure handling

If package or tag qualification fails:

- do not move the tag;
- stop recommending the affected release;
- document the defect prominently when appropriate;
- fix through a new reviewed commit and patch version;
- preserve failed workflow and verification evidence; and
- never replay an old Repora reconciliation or managed-artifact plan as part of release recovery.

## Exit condition

A source version is qualified only after the exact tagged package passes checksum, metadata, extraction, version, support-file and Linux smoke verification, plus any explicitly declared capability checks. Historical binary publication evidence is not a prerequisite for new source tags.
