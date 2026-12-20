# ryesig - Rye Script Signing Tool

A command-line tool for signing and verifying Rye scripts using Ed25519 signatures.
It shares the exact signature parser/formatter with the Rye loader.

## Installation

Build it from the repository:

```bash
go build -o ryesig ./cmd/ryesig
./ryesig --help
```

Or run directly:

```bash
go run ./cmd/ryesig --help
```

## Usage

### Generate a Key Pair

```bash
./ryesig --generate [output-path]
```

Creates `[output-path].pub` and `[output-path].priv`. If no path is given, it defaults
to `keys`. Private key files are written with mode `0600`. Existing files are not
overwritten unless `--force` is passed.

Example:

```bash
./ryesig --generate my_keys
# Creates my_keys.pub and my_keys.priv
```

### Sign a Script

```bash
./ryesig --sign <private-key-path> <script-path>
```

Signs the exact script bytes and appends the final trailer:

```text
;ryesig <hex-encoded-ed25519-signature>
```

If the script already has a valid trailer, it is removed before signing so the latest
content is signed exactly once. A malformed existing trailer is rejected.

Example:

```bash
./ryesig --sign my_keys.priv my_script.rye
```

### Verify a Script

```bash
./ryesig --verify <public-key-path> <script-path>
```

Verifies the trailer signature against the exact signed payload.

Example:

```bash
./ryesig --verify my_keys.pub my_script.rye
```

### Check a Script Trailer

```bash
./ryesig --check <script-path>
```

Checks that the script ends with a well-formed `;ryesig <hex>` trailer. This does not
verify the signature cryptographically; use `--verify` for that.

### Sign a Project Manifest

```bash
./ryesig --sign-project --key <private-key> --root <project-root> --manifest <manifest-path>
```

Walks `<project-root>`, hashes every `*.rye` file, and writes a signed manifest plus a
`.sig` sidecar. List the manifest in a policy's `project_manifests` so imported files
covered by the manifest do not each need their own trailer.

### Verify a Project Manifest

```bash
./ryesig --verify-project --key <public-key> --manifest <manifest-path>
```

Verifies the manifest signature and that every listed file still matches its hash.

## Options

- `--help`, `-h`: Show help message
- `--generate`, `-g [path]`: Generate a new Ed25519 key pair and save to `[path]`
- `--sign`, `-s <key-path>`: Sign the script using the private key at `<key-path>`
- `--verify`, `-v <key-path>`: Verify the script using the public key at `<key-path>`
- `--check`, `-c`: Check that the script has a well-formed signature trailer
- `--sign-project`, `-sp`: Sign a project manifest covering all `*.rye` files
- `--verify-project`, `-vp`: Verify a project manifest and all listed files
- `--key`, `-k <path>`: Key path for project commands
- `--root <path>`: Project root for `--sign-project`
- `--manifest`, `-m <path>`: Manifest path for project commands
- `--output`, `-o <path>`: Output path for generated files
- `--force`, `-f`: Force overwrite of existing key files

## Signature Format

The trailer must be the final line of the script:

```text
;ryesig <128-hex-char-ed25519-signature>
```

The signed payload is the exact byte content before the line separator preceding the
trailer line. No whitespace trimming is performed, and no code may follow the trailer
(only one optional final newline is allowed).

## Security Considerations

- Keep your private key secure and offline. Anyone with the private key can sign scripts.
- Public keys can be shared freely and belong in policies or `/etc/rye/trusted_keys`.
- Only public keys belong on runtime hosts.
- Do not rely on user-writable local files for enforcement.

## Integration with Rye's Code Signing System

Rye enforces signatures when a policy enables `codesig` (root-owned system policy,
scoped `/etc/rye/policies/*.yaml`, or an embedded policy). For a non-skippable production
binary, build with the embedded policy and the `require_codesig` tag:

```bash
go build -o ryesig ./cmd/ryesig
./ryesig --generate release-key
./ryesig --sign release-key.priv main.rye
# Put release-key.pub in the embedded policy, then:
./build_secure -policy policy.yaml -require-codesig -output rye-locked
```

For details, see the [security documentation](../../security/README.md).

## Testing

```bash
go test ./cmd/ryesig
go test ./security ./loader
```

`go test ./cmd/ryesig` includes a full-circle locked-build integration test that builds
this tool, generates keys/policy, builds a `require_codesig` binary via a temporary
`go -overlay`, and verifies both signed execution and rejection paths. Use `-short` to
skip the build-heavy integration test.
