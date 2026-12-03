# Release Retrieval and Verification

## Scope

The `internal/releaseclient` package retrieves public GitHub Releases from the canonical `xBukoPie/Agent-Hub` repository. It is a standalone verification layer; it does not yet trigger an update, launch an installer, or alter the installed application.

## Required release assets

Every signed release must include:

- `release-manifest.json` — canonical manifest bytes signed by two distinct active Ed25519 keys.
- `release-manifest.signatures.json` — canonical detached signature set.
- Every installer or executable payload listed in the manifest, with the exact filename and byte size recorded in GitHub Release metadata.

Every non-metadata release asset must be listed in the signed manifest. Unsigned extra payloads are rejected. The manifest version must match the Git tag (`vMAJOR.MINOR.PATCH[-suffix]`), and the signed channel must match the GitHub prerelease flag and requested channel.

## Retrieval and trust boundary

- The production client is fixed to `api.github.com/repos/xBukoPie/Agent-Hub`.
- HTTPS is required. Redirects are limited to five and must remain on the explicit GitHub release host allowlist.
- API metadata and small signature assets have bounded response sizes and a 20–30 second request timeout. Payload downloads are capped at 30 minutes and the signed asset size.
- Draft releases, duplicate asset names, invalid asset metadata, missing signed files, mismatched sizes, wrong channels, and mismatched tags are rejected.
- The newest testing release is selected by its published timestamp. A malformed newest release fails closed; the client does not silently fall back to an older package.
- The release manifest is verified against the application's supplied trust keyring before payload download.
- Payloads are streamed to temporary files, bounded by the signed size, and checked against the signed SHA-256 digest before the path is returned.
- The caller owns and must remove the verified temporary file after its use.

The client never executes an installer. A future updater must pass only a returned, verified temporary path to its separately reviewed installer handoff.

## Current limitations

- The application does not yet embed production public keys or instantiate this client in the UI/updater.
- The current tag-driven testing-release workflow does not yet publish the required signed manifest and signature assets. Existing unsigned releases are intentionally rejected by this client.
- No automatic update checks, downloads, installation, rollback, or restart behavior is implemented by this package.
- Production signing keys have not been provisioned. Tests use ephemeral in-memory keys only.

## Tests

The package tests use an in-process HTTP test server and generated test-only Ed25519 keys. They cover valid signed retrieval, tag/channel/draft rejection, unsigned extra assets, digest verification, and redirect host restrictions.


## Desktop updater integration

The Wails updater service exposes the installed version and update status to the Settings page. Checks are user-initiated and stable-channel only. If the embedded trust root is unprovisioned, the service reports an explicit error and does not contact the release endpoint. An available signed release enables a separate explicit download/install action and reports byte progress, estimated transfer rate, and estimated remaining time when measurable.

The service stages a copy of the bundled helper and the verified installer in a temporary handoff directory, writes a one-time request, starts the helper, and then quits the main application. The helper waits for the parent process to exit, independently verifies the signed manifest and installer digest using the same embedded trust root, and backs up the per-user installation to a sibling directory on the same volume. It runs the NSIS installer silently, launches the new application, and waits up to 120 seconds for the frontend to acknowledge startup over a loopback-only listener using a random one-time token. Failure restores the backup and attempts to relaunch the previous version.

Windows helper tests use ephemeral signing keys to verify 2-of-3 manifest authentication and installer digest enforcement, and exercise rollback-directory creation and restoration. These tests do not replace full installer handoff testing on a real Windows desktop.

The helper currently supports per-user installation paths under `%LOCALAPPDATA%\\Programs`. Machine-wide installations and custom paths outside that per-user directory are rejected rather than attempting an unprivileged or ambiguous update. Installations created by older packages without the helper must be manually reinstalled once with a complete package before they can self-update.

The signed stable publishing procedure is in `scripts/publish-signed-release.ps1`. It requires a matching embedded trust root and a valid 2-of-3 signature set, verifies the manifest's payload sizes and SHA-256 hashes, and publishes immutable release assets to the canonical repository.
