# Security Testing

Security tests include Go unit/integration tests and optional Linux sandbox tests.

## Code Signing

Real code-signing tests are Go tests:

```bash
go test ./security ./loader ./cmd/ryesig
```
A locked build is tested by generating an embedded policy and building with
/`-tags require_codesig` in `cmd/ryesig/integration_test.go`. The integration test uses
`go build -overlay` so it does not leave generated files in the repository. It is
included in normal `go test ./cmd/ryesig` runs and skipped with `-short`. Separately,
the build intentionally fails if the generated policy is missing, does not enforce
`codesig`, or has no inline keys.

## Root `/etc/rye` System Policy Tests

These tests use real files under `/etc/rye` and therefore require root:

```bash
sudo ./security/test_system_policy_root.sh
```

They verify scoped policy selection/specificity, startup policy-path logging,
path-component boundaries, symlink resolution, global default and mandatory overrides,
ambiguous scopes, insecure permissions, and malformed YAML. The script refuses to touch
an existing `/etc/rye` unless `RYE_ROOT_TEST_REPLACE_ETC_RYE=1` is set, in which case it
backs up and restores it.

## Landlock Tests

```bash
rye -landlock -landlock-profile=readonly security/test_landlock_comprehensive.rye readonly
rye -landlock -landlock-profile=readexec security/test_landlock_comprehensive.rye readexec
rye -landlock -landlock-profile=custom -landlock-paths=landlock_test/readable:r,landlock_test/writable:rw security/test_landlock_comprehensive.rye custom
```

## Seccomp Tests

```bash
rye -seccomp-profile=strict security/test_seccomp_comprehensive.rye strict
rye -seccomp-profile=readonly security/test_seccomp_comprehensive.rye readonly
```

## Notes

- Landlock and Seccomp are Linux-only.
- Code signing keys must be managed outside the runtime host; only public keys belong in policies/files.
- Use an embedded policy or a root-owned `/etc/rye/` policy for enforcement. Local `.ryesec` files are not loaded.
