# Distribution and Update Architecture

## Status

Architecture decision approved on 2026-12-03. This document records the Phase 9 distribution direction; it does not claim that packaging, installation, or updating is implemented.

## Repository and release model

- Keep source code, CI workflows, GitHub Releases, and downloadable installer assets in `xBukoPie/Agent-Hub`.
- Do not create a separate release repository.
- Keep all owner-directed development commits on `main`; do not create development branches.
- Use Git tags as immutable release identifiers. A release tag must match the application version.
- Publish permanent downloadable packages as GitHub Release assets, not as long-lived Actions artifacts.
- The updater reads release metadata and downloads assets from the main repository's GitHub Releases endpoints. It must not depend on Actions artifact URLs.

## CI storage policy

- Normal pushes run verification only; they do not upload installer packages.
- Release builds run only for an explicit version tag or an authorized manual release workflow.
- Actions artifacts are temporary diagnostics/test outputs only. Configure a short retention period (target: 3 days) for any artifacts that are uploaded.
- Do not upload duplicate installer copies to multiple workflow artifacts.
- Do not delete workflow runs or artifacts required to diagnose an active release.
- GitHub Release assets are retained as distribution files and are not subject to Actions artifact retention.

The current Windows CI workflow does not upload artifacts, so no retention change is needed there yet. Apply the short retention setting when a release-build workflow first introduces temporary artifacts.

## Current toolchain audit

- The repository currently declares `github.com/wailsapp/wails/v3 v3.0.0` and Go 1.26.
- The repository currently has no Wails `build/` configuration directory, root Wails `Taskfile.yml`, or `wails.json`. The generated packaging scaffold therefore needs to be established and validated before a package command can be relied on.
- Current Wails v3 documentation describes a Windows packaging command and NSIS installer customization, but the exact output and required tooling must be verified against the pinned v3.0.0 CLI rather than copied from a different Wails version.
- No production release assets or published GitHub Releases currently exist in this repository.

## Distribution components

1. **Agent Hub application** — the installed Wails desktop application.
2. **In-app update service** — checks release metadata, presents version/release notes, asks before downloading, and reports download progress.
3. **Independent update helper** — runs after the main application exits, validates the downloaded package, performs replacement/install work, and starts Agent Hub again only after success.
4. **Initial installer** — a standalone Windows installer for first installation, repair, and reinstall.

The updater and installer must remain separate from the running application process. The exact Windows packaging technology and helper implementation must be selected after validating compatibility with the repository's Wails 3 toolchain.

## Update lifecycle

1. Check the main repository's GitHub Releases for a compatible newer stable release.
2. Show the current and target versions, release notes, package size, and an explicit install action.
3. Download to a temporary location and show progress, transfer rate, and estimated remaining time when measurable.
4. Verify package integrity and publisher authenticity before execution or installation.
5. Ask the application to shut down cleanly.
6. Start the independent helper and wait for it to report a successful handoff.
7. Stage the update, preserve the prior working installation until the new version is ready, then switch to the new version.
8. Launch Agent Hub and verify startup. If replacement or startup fails, restore the previous version and report the failure.

No update may silently install, execute an unverified package, or delete the previous working version before the replacement is ready. Closing the main window must not accidentally terminate an active installation helper.

## Integrity and signing requirements

- Every release package must have a SHA-256 digest.
- Production updates must also verify a trusted digital signature before installation. The verification public key or publisher identity must be pinned in the application; it must not be downloaded from the same release endpoint as the package.
- Signing credentials must never be committed to the repository or embedded in build scripts.
- If production signing credentials are unavailable, builds may be published as explicitly unsigned testing releases, but the updater must not present them as trusted production updates.
- Never treat a successful HTTPS download or a matching checksum hosted beside the package as a substitute for publisher signature verification.

The concrete signing format, key custody, certificate provisioning, and timestamping process remain to be selected during the packaging-toolchain audit.

## Resource and failure behavior

- Keep update checks user-initiated or low-frequency; do not perform background model inference or other unrelated work.
- Bound download size, timeouts, retries, and temporary disk usage.
- Do not download a second copy when a verified package for the same version is already present.
- Preserve user data and application configuration during install, repair, rollback, and uninstall.
- Never remove user Vaults, Projects, credentials, or other user-owned data as part of an application update.
- Record actionable update errors without logging credentials, signed URLs, or other secrets.

## Implementation sequence

1. Complete the Wails 3 Windows build and installer audit against the pinned CLI and establish the missing project packaging scaffold.
2. Select the Windows installer and independent-helper approach, including signing and rollback mechanics.
3. Add reproducible Windows packaging and local install/repair/uninstall verification.
4. Add a tag-driven release workflow that publishes packages to this repository's GitHub Releases.
5. Add release metadata, package integrity verification, and the in-app update experience.
6. Add the independent update helper and test interrupted, failed, and rollback scenarios.
7. Review runtime footprint, startup time, package size, and Windows compatibility.

Until each step is implemented and tested, the corresponding capability must be described as planned rather than available.
