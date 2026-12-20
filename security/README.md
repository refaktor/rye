# Security Package

This package provides security features for Rye:

* system call filtering — **seccomp** (Linux)
* filesystem access control — **landlock** (Linux)
* code signing verification — **Ed25519**

## Unified Security Policy

All security features are configured through a policy system. Policies can come from:

1. **Embedded** (compiled into the binary) — highest priority, cannot be bypassed
2. **System global lock** (`/etc/rye/mandatory.yaml`) — applies to every Rye invocation
3. **System scoped policies** (`/etc/rye/policies/*.yaml`) — apply only to matching projects/scripts
4. **System global default** (`/etc/rye/security.yaml`) — applies when no scoped policy matches
5. **CLI flags** — lowest priority, development features only (code signing cannot be enabled via CLI)

Local `.ryesec` files are **not** loaded as policy. Their directory is usually user-writable,
so a non-root user could remove or replace them. Use an embedded or root-owned system policy
for any enforcement.

An existing but insecure or malformed system policy is a fatal error. Rye does not silently
fall back to a weaker policy.

### Policy File Format

```yaml
version: "1.0"
description: "My application security policy"

seccomp:
  enabled: true
  profile: strict      # strict, readonly
  action: kill         # errno, kill, trap, log

landlock:
  enabled: true
  profile: custom      # readonly, readexec, custom
  paths:
    - "/app:r"
    - "/data:rw"
    - "/tmp:rw"

codesig:
  enforced: true
  public_keys:         # Inline keys (hex-encoded Ed25519, 32 bytes)
    - "827ba5f0..."
  public_keys_file: "/etc/rye/trusted_keys"  # Optional additional keys
  project_manifests:                          # Optional signed project manifests
    - "/opt/payments/rye-signatures.json"

mandatory: true        # Cannot be relaxed by CLI flags
```

Policy files and key files must be owned by root and not writable by group or others.
Their directories must also be root-owned and not group/other writable.

## Locked Code-Signing Build (`require_codesig`)

For production, build a binary that always enforces code signing using a compiled-in
policy and inline public keys. This mode cannot be disabled by flags, environment
variables, local files, or the REPL.

```yaml
# policy.yaml
version: "1.0"
codesig:
  enforced: true
  public_keys:
    - "<64-hex-char-ed25519-public-key>"
mandatory: true
```

```bash
go run cmd/ryesecgen/main.go \
  -input policy.yaml \
  -output security/policy_embedded_gen.go

./build_secure -policy policy.yaml -require-codesig -output rye-locked
```

`require_codesig` has compile-time checks:

- the generated embedded policy must exist;
- it must enforce `codesig`;
- it must contain at least one inline public key.

At runtime, locked builds reject unsigned code, ignore non-embedded policies, disable
interactive REPL/HTTP/template/ryk modes and appended `-do`/`-sdo`/`-ctx` code, and
enforce signatures on scripts, imports, scenario files, and `.rye-here` files. Failures
exit with a non-zero status.

## Script Signature Format

A signed script must end with a trailer line:

```
; Your Rye script here
print "Hello"
;ryesig <128-hex-char-ed25519-signature>
```

The signed payload is the **exact byte content before the line separator preceding the
trailer line**. No whitespace trimming is performed. Any change to the script bytes
invalidates the signature, and no code may follow the trailer line (only an optional
final newline is allowed).

`cmd/ryesig` can generate keys, sign scripts, verify signatures, check trailers, and
sign/verify project manifests.

## Signed Project Manifests

A multi-file project can be covered by a single signed manifest instead of signing
every imported module individually. The manifest lists each file's SHA-256 hash and
is itself signed with an Ed25519 key:

```bash
ryesig --sign-project \
  --key release.priv \
  --root /opt/payments \
  --manifest /opt/payments/rye-signatures.json
```

This creates `rye-signatures.json` plus a `rye-signatures.json.sig` sidecar. List the
manifest path in a policy's `project_manifests`:

```yaml
codesig:
  enforced: true
  public_keys:
    - "<release public key>"
  project_manifests:
    - "/opt/payments/rye-signatures.json"
```

When code signing is enforced, an imported/loaded file is accepted if either:

- it ends with a valid `;ryesig` trailer, or
- it is listed in a verified manifest and its content hash matches.

Manifest matching is by literal cleaned absolute path (symlinks are not resolved), so
symlinked files must be signed individually. Manifest entries may not escape the
project root. A tampered file or a tampered manifest fails verification.

```bash
ryesig --verify-project --key release.pub --manifest /opt/payments/rye-signatures.json
```

Notes:

- The manifest path in the policy comes from a trusted (root-owned or embedded)
  policy; the manifest contents are trusted only after signature verification.
- A manifest does not prevent rollback to an older valid signed manifest; combine
  with deployment controls and (future) version/expiry metadata for rollback protection.

## Code Signing Activation

### Embedded / locked (recommended)

Use `-tags "embed_security,require_codesig"` (or `build_secure -require-codesig`)
with inline keys as shown above. Install the resulting binary root-owned.

### System-wide policy

Global lock for all Rye scripts on the machine:

```bash
sudo install -d -o root -g root -m 0755 /etc/rye
sudo install -o root -g root -m 0644 policy.yaml /etc/rye/mandatory.yaml
sudo install -o root -g root -m 0644 trusted_keys /etc/rye/trusted_keys
```

Global default used only when no scoped policy matches:

```bash
sudo install -o root -g root -m 0644 default-policy.yaml /etc/rye/security.yaml
```

### Scoped system policies for specific projects/scripts

Put policy files in `/etc/rye/policies/` with an `applies_to` list. Entries are
canonicalized and matched as either an exact script file or a directory prefix on a
path-component boundary (so `/opt/app` does not match `/opt/app-evil`). Symlinks are
resolved before matching.

```bash
sudo install -d -o root -g root -m 0755 /etc/rye/policies
sudo tee /etc/rye/policies/payments.yaml >/dev/null <<'EOF'
version: "1.0"
description: "Payments project scripts"

applies_to:
  - "/opt/payments"
  - "/srv/ops/deploy-payments.rye"

codesig:
  enforced: true
  public_keys:
    - "<64-hex-ed25519-public-key>"
mandatory: true
EOF
sudo chown root:root /etc/rye/policies/payments.yaml
sudo chmod 644 /etc/rye/policies/payments.yaml
```

Rules:

- `/etc/rye/mandatory.yaml` overrides all scoped policies and applies globally.
- In `/etc/rye/policies/`, the matching policy with the longest canonical `applies_to`
  path wins. Equal-specificity matches are rejected as ambiguous.
- Scoped policies only apply when a script path is present. REPL/`-do`/stdin have no
  script path, so only global policies affect them.
- All entries in `/etc/rye/policies/` are parsed and checked; an insecure or malformed
  policy is fatal, even if it does not match the current script.
- `applies_to` is only accepted in `/etc/rye/policies/`; global files must not set it.

If `public_keys_file` is used, keys from the file are appended to inline keys.

## Seccomp

| Profile | Description |
|---------|-------------|
| `strict` | Minimal syscalls for Go runtime, blocks execve |
| `readonly` | Allows network, blocks file write syscalls |

| Action | Behavior |
|--------|----------|
| `errno` | Return EPERM |
| `kill` | Terminate immediately |
| `trap` | Send SIGSYS |
| `log` | Log but allow (debugging only) |

## Landlock

| Profile | Description |
|---------|-------------|
| `readonly` | Read-only access to specified paths |
| `readexec` | Read and execute access |
| `custom` | Per-path permissions: `r`, `w`, `x` |

## Threat Model

Code signing controls which external Rye code a trusted binary will parse/evaluate.
It does not sandbox a signed script, and it cannot stop a non-root user from running
other tools or a separately built Rye binary. For untrusted users, combine locked
code-signing builds with OS execution controls (AppArmor/SELinux, allowlisted
binaries, containers, read-only root) and seccomp/Landlock.

Private signing keys must never be stored on the runtime host.
