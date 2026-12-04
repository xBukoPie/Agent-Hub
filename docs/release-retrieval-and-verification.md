# Release Retrieval and Verification

## Scope and implementation status

The release retrieval client, in-app Windows updater, and independent update helper are implemented. The updater is integrated with the Settings UI and is user-initiated; it does not perform background update checks.

Production key provisioning, a signed stable release, and local Windows installation/update/rollback validation remain release gates. The embedded trust file currently has epoch 0 and no active keys, so the updater deliberately fails closed with an explicit trust-not-provisioned error.

## Required release assets

Every signed release must include:

- `release-manifest.json` — canonical manifest bytes signed by two distinct active Ed25519 keys.
- `release-manifest.signatures.json` — canonical detached signature set.
- Every installer or executable payload listed in the manifest, with exact filenames and byte sizes recorded in GitHub Release metadata.

Every non-metadata release asset must be listed in the signed manifest. Unsigned extra payloads are rejected. The manifest version must match the Git tag (`vMAJOR.MINOR.PATCH[-suffix]`), and the signed channel must match the GitHub prerelease flag and requested channel.

The stable publishing script requires the exact same three-key public trust root to be embedded in the source and supplied to the publishing command. It validates tag/version consistency, the 2-of-3 signature set, required payloads, sizes, and SHA-256 digests before publishing.

## Retrieval and trust boundary

- The production client is fixed to `api.github.com/repos/xBukoPie/Agent-Hub`.
- HTTPS is required. Redirects are limited to five and must remain on the explicit GitHub release host allowlist.
- API metadata and small signature assets have bounded response sizes and request timeouts. Payload downloads are capped by time and the signed asset size.
- Draft releases, duplicate asset names, invalid asset metadata, missing signed files, mismatched sizes, wrong channels, and mismatched tags are rejected.
- The newest eligible release is selected by its published timestamp. A malformed newest release fails closed; the client does not silently fall back to an older package.
- The release manifest is verified against the application's embedded trust keyring before payload download.
- Payloads are streamed to temporary files, bounded by the signed size, and checked against the signed SHA-256 digest before the verified path is returned.
- The caller owns and removes the verified temporary file after use.

The release client never executes an installer. Only a returned, verified temporary path is passed to the separately reviewed Windows updater handoff.

## In-app updater and Windows helper

The Wails updater service exposes the installed version and update status to the Settings page. Stable-channel checks are explicit user actions. If the embedded trust root is unprovisioned, the service reports an error and does not treat any release as trusted.

An available signed release enables a separate explicit download/install action. The UI reports byte progress, estimated transfer rate, and estimated remaining time when measurable.

The service stages a copy of the bundled helper and the verified installer in a temporary handoff directory, writes a one-time request, starts the helper, and quits the main application only after the helper starts successfully.

The helper:

1. Waits for the parent application process to exit.
2. Independently verifies the signed manifest and installer digest using its embedded trust keyring.
3. Validates the handoff and per-user installation paths.
4. Backs up the existing per-user installation.
5. Runs the NSIS installer silently.
6. Starts the updated application and waits up to 120 seconds for a frontend startup acknowledgement over a loopback-only listener using a random one-time token.
7. Retains the new installation only after acknowledgement; otherwise restores and attempts to relaunch the previous version.

The helper supports per-user installation paths under `%LOCALAPPDATA%\\Programs`. Machine-wide installations and custom paths outside that per-user directory are rejected. Installations created by older packages without the helper must be manually reinstalled once with a complete package before they can self-update.

## Tests and current limitations

Automated tests use in-process HTTP test servers and ephemeral Ed25519 keys. They cover signed retrieval, tag/channel/draft rejection, unsigned extra assets, digest verification, redirect restrictions, helper signature verification, installer digest enforcement, and rollback-directory operations.

The hosted Windows CI and package workflow also compile/test the code, build the per-user NSIS installer, check package-size budgets, and perform a silent-install smoke test that verifies both executables are installed. These hosted checks do not replace local desktop testing.

Still outstanding:

- Production public keys have not been provisioned; the embedded trust file intentionally contains no active keys.
- No signed stable release has been published.
- Local Windows install, upgrade, invalid-digest rejection, installer-failure rollback, startup-timeout rollback, and uninstall behavior have not been validated on the target desktop.
- Runtime measurement on the target low-end laptop has not been recorded.
- Ed25519 release signatures are not Windows Authenticode signatures. No Authenticode publisher certificate is configured.

See `docs/release-signing-and-key-management.md` and `docs/windows-update-validation.md` for the operational procedures and release gates.
