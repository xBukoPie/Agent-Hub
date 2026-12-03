# Release Signing and Key Management

## Security model

Agent Hub uses a 2-of-3 Ed25519 release-signing policy. A release manifest is accepted only when at least two distinct, active trusted keys sign the exact canonical manifest bytes. A checksum alone is not publisher authentication.

The three private keys must be held independently. Do not place all three private keys in GitHub Actions Secrets or store them together on one workstation. The repository and release workflow must never contain private keys. Public keys may be embedded in the application after they have been generated and independently verified.

## Key roles

- **Key A — primary signer:** used for routine release authorization.
- **Key B — independent co-signer:** held separately and used to approve releases.
- **Key C — recovery signer:** kept offline for recovery and rotation.

All three are cryptographically equal. The role labels are operational guidance, not different permission levels. Any two active keys can authorize a release or trust-store transition.

## Manifest format and verification

- Release metadata is serialized as canonical JSON using the Go struct field order defined by the releasesecurity package.
- Signatures are detached Ed25519 signatures over the exact manifest bytes.
- A signature set identifies each signer by a stable key ID.
- Duplicate signer IDs are rejected.
- Unknown or revoked signers do not count toward the threshold.
- Exactly three active public keys must be present in a trust snapshot.
- Release schema version, channel, semantic version, publication timestamp, asset names, sizes, and SHA-256 digests are validated.
- The package is streamed through a size-bounded SHA-256 verifier before it may be handed to an installer.

## Trust-store rotation

A trust-store update is itself canonical JSON and must be signed by two distinct keys in the current trust store. Its epoch must be greater than the current epoch.

- Existing key IDs cannot be rebound to different public-key material.
- Revoked key IDs are permanent and cannot be reactivated.
- Previously revoked IDs cannot be removed from revocation history.
- Removing an active key requires adding its ID to the revoked list.
- The replacement trust store must contain exactly three active keys.
- A single key cannot authorize a trust-store update by itself.

For normal rotation, generate a replacement key offline, distribute its public key in a trust-store update signed by two currently active keys, verify that clients have received the update, and only then revoke/retire the old key in a later threshold-signed update. Keep at least three active keys throughout the transition.

## Key custody and operational procedure

1. Generate each Ed25519 key pair independently on a trusted offline device or hardware-backed environment.
2. Export only the public key to the repository's reviewed trust configuration.
3. Keep each private key encrypted and physically/logically separate. Maintain offline recovery material.
4. Require two people or two separately controlled environments to approve each production release.
5. Never print private key material in terminal logs, CI logs, issue comments, or chat.
6. If one key is suspected compromised, do not use it. Use the other two active keys to sign a trust update that revokes it and installs a replacement.
7. If two keys are compromised, the 2-of-3 trust root is compromised; recovery requires a separately distributed application update or another pre-established recovery mechanism.

## Current implementation boundary

The releasesecurity package implements canonical manifest validation, 2-of-3 detached signature verification, trust-store transition verification, streamed asset size/digest checks, encrypted private-key handling, and canonical manifest generation. The `cmd/releasekey` utility supports offline key generation, manifest generation, incremental detached signing, and complete signature verification. These components have automated tests.

The standalone `internal/releaseclient` package retrieves GitHub Releases, validates channel/tag/release metadata against the signed manifest, restricts HTTPS hosts and redirects, rejects unsigned extra payloads, and downloads manifest-authenticated assets with streamed size and SHA-256 verification. The in-app updater calls this layer only on explicit user request. The separate Windows update helper independently re-verifies the signed manifest and installer before running NSIS, backs up the per-user install directory, and requires a frontend startup acknowledgement before deleting the rollback copy.

The `scripts/publish-signed-release.ps1` publishing script checks that the supplied keyring matches the public trust root embedded in the source, verifies the 2-of-3 signature set, checks every manifest asset's exact size and SHA-256, and publishes the release to the same repository. The bootstrap trust file currently contains no keys, so the application and helper fail closed and cannot check or install updates. The current tag-driven workflow remains an explicitly unsigned testing-prerelease workflow and is not offered by the stable updater. Production key provisioning under independent custody and local Windows installation/rollback testing remain mandatory release gates.


## Offline signing utility

Build and run the utility from the repository root:

```powershell
go run ./cmd/releasekey help
```

The utility provides four commands:

- `keygen`: generates one Ed25519 key pair. The private key is encrypted with AES-256-GCM using a key derived with PBKDF2-HMAC-SHA256 (600,000 iterations). It requires a passphrase of at least 16 bytes. Both output files are created exclusively; existing files are never overwritten.
- `sign`: adds one detached signature to a manifest. It verifies that the private key matches an active key in the supplied keyring and rejects duplicate, unknown, revoked, or invalid existing signatures. The first signature is an intermediate file; the second distinct signer completes the threshold.
- `verify`: verifies the manifest and the complete 2-of-3 signature set.
- `manifest`: hashes the exact release files and writes canonical manifest JSON. Asset entries are sorted by filename and the output is created exclusively.

Create the manifest only after the final Windows executable and installer have been built. Run this from the repository root, using the exact filenames that will be attached to the GitHub Release:

```powershell
go run ./cmd/releasekey manifest --version 0.1.0 --channel testing --asset Agent-Hub.exe=bin/Agent-Hub.exe --asset Agent-Hub-amd64-installer.exe=bin/Agent-Hub-amd64-installer.exe --out release-manifest.json
```

The command calculates each file's size and SHA-256 digest directly, rejects symlinks and unsafe/duplicate asset names, and refuses to overwrite an existing manifest. Treat the manifest as immutable after the first signer signs it. If any release asset changes, generate a new manifest and obtain both signatures again.

Passphrases are read from standard input, never from command-line arguments or environment variables. The executable refuses interactive terminal input to prevent terminal echo. Pipe the passphrase from a trusted password manager or a secure prompt helper. Do not use a literal password in a command, script, shell history, environment variable, or CI secret. This PowerShell helper prompts without displaying the passphrase; the plaintext exists briefly in process memory while it is piped:

```powershell
function Invoke-ReleaseKey {
  param([Parameter(Mandatory)][string[]]$ToolArgs)

  $secure = Read-Host "Signing passphrase" -AsSecureString
  $ptr = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($secure)
  try {
    $plain = [Runtime.InteropServices.Marshal]::PtrToStringBSTR($ptr)
    $plain | & go run ./cmd/releasekey @ToolArgs --passphrase-stdin
    if ($LASTEXITCODE -ne 0) { throw "releasekey failed with exit code $LASTEXITCODE" }
  }
  finally {
    [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($ptr)
    $plain = $null
    $secure.Dispose()
  }
}

New-Item -ItemType Directory -Force .\release-keys | Out-Null
Invoke-ReleaseKey -ToolArgs @("keygen", "--id", "key-a", "--private-out", ".\release-keys\key-a.private.json", "--public-out", ".\release-keys\key-a.public.json")
```

Create each key on its own trusted offline device and use a different passphrase for each key. On Windows, place private-key files on an encrypted volume with access restricted to the key custodian; file mode bits alone do not establish Windows ACL isolation. Keep the public-key records separate from private-key files. The repository ignores the conventional `release-keys/` directory and `*.private.json` files as an additional accidental-commit safeguard, not as a substitute for offline custody.

To sign, first prepare the exact canonical manifest and the current trusted keyring. The keyring has this structure (replace the sample key values with the three generated public keys):

```json
{"epoch":1,"keys":[{"id":"key-a","publicKey":"BASE64_PUBLIC_KEY_A"},{"id":"key-b","publicKey":"BASE64_PUBLIC_KEY_B"},{"id":"key-c","publicKey":"BASE64_PUBLIC_KEY_C"}],"revokedKeyIds":[]}
```

Each signer independently runs the command below with their own encrypted private-key file and passphrase. Use the secure prompt helper above for each signer; the second signer uses the signature file produced by the first signer:

```powershell
Invoke-ReleaseKey -ToolArgs @("sign", "--manifest", ".\release-manifest.json", "--key", ".\release-keys\key-a.private.json", "--keyring", ".\trusted-keys.json", "--signatures", ".\release-manifest.signatures.json")
```

Verify the completed signature set before publishing:

```powershell
go run ./cmd/releasekey verify --manifest .\release-manifest.json --signatures .\release-manifest.signatures.json --keyring .\trusted-keys.json
```

The tool does not upload releases, provision trust roots, or integrate with the in-app updater. Do not create production keys or publish a trusted release until the public-key provisioning and updater-verification stages are complete.


## Windows Authenticode distinction

The 2-of-3 Ed25519 signatures authenticate the release manifest and payloads to Agent Hub's own updater. They are not Windows Authenticode signatures. They do not make Windows display a verified publisher identity or eliminate SmartScreen reputation warnings. Authenticode signing would require a separate publisher certificate and signing process; no such certificate is currently configured.