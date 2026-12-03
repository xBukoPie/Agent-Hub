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
