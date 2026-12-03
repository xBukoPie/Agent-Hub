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

The releasesecurity package implements canonical manifest validation, 2-of-3 detached signature verification, trust-store transition verification, and streamed asset size/digest checks with automated tests.

The application does not yet embed production public keys, invoke this verifier in an updater, or sign GitHub Releases. The current tag-driven workflow remains an explicitly unsigned testing-prerelease workflow. Do not treat it as trusted production distribution. The next implementation stage must provision the three public keys, add a controlled signing ceremony/tool, publish signed manifest assets, and integrate verification into the updater before any trusted update can be offered.
