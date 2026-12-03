# Distribution and Update Architecture

## Status

Architecture decision approved on 2026-12-03. The Windows packaging foundation is now implemented as a smoke-build path; local installation validation, public releases, and updating are not yet complete.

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

The current Windows CI workflows do not upload Actions artifacts, so no retention change is needed. The tag-driven testing-release workflow publishes the executable, installer, and SHA-256 checksum file directly as GitHub Release assets; it does not create temporary Actions artifacts.

## Current toolchain audit

- The repository currently declares `github.com/wailsapp/wails/v3 v3.0.0` and Go 1.26.
- The repository now has a Wails Taskfile scaffold (`Taskfile.yml`, `build/Taskfile.yml`, and `build/windows/Taskfile.yml`) plus `build/config.yml` and Windows metadata files.
- The scaffold and NSIS task follow the pinned Wails v3.0.0 source conventions. The package output is `bin/Agent-Hub-amd64-installer.exe`; the Windows x64 executable is `bin/Agent-Hub.exe`.
- The `windows-package-check.yml` workflow builds the per-user installer when manually dispatched or when the packaging workflow / `.gitignore` changes. Ordinary application source pushes continue to run verification only. It does not upload Actions artifacts or create a GitHub Release.
- Hosted Windows packaging validation passed on 2026-12-03 at commit `7b46b53013654874a02f423a52caa46935bd72c7`; the run produced a 20,709,888-byte `Agent-Hub.exe` and a 9,784,927-byte NSIS installer.
- The `windows-testing-release.yml` workflow now runs only for explicitly pushed `vMAJOR.MINOR.PATCH` tags. It validates the tag against all three application version sources, builds the Windows x64 executable and per-user installer, generates SHA-256 checksums, and publishes the files as an unsigned GitHub prerelease. It does not upload Actions artifacts or publish a stable/latest release.
- No testing or production GitHub Release has been published by this workflow implementation. The current package is unsigned; checksum files do not authenticate the publisher.


## Windows packaging foundation (implemented; smoke-only)

The initial Windows x64 packaging path is implemented with the Wails v3.0.0 Taskfile conventions and NSIS.

- Product metadata is aligned to the current application: Agent Hub, executable `Agent-Hub.exe`, version `0.1.0`, publisher display `xBukoPie`, and product identifier `io.github.xbukopie.agenthub`.
- The default installer scope is per-user. The installation directory defaults to `%LOCALAPPDATA%\\Programs\\Agent Hub`; administrator elevation is not requested for the default path. Machine scope is available only when explicitly requested.
- The installer creates a Start Menu shortcut and offers an optional Desktop shortcut.
- Wails generates the WebView2 bootstrapper. The installer checks for the runtime and invokes the bootstrapper only when the runtime is not detected.
- Uninstall removes the installed executable, uninstaller, shortcuts, and uninstall registry entry. It does not recursively remove AppData or WebView2 profile data, and it does not touch Vaults, Projects, credentials, or configuration.
- The package currently has no validated high-resolution application icon and is unsigned. It is a smoke package, not a public release candidate.
- The manually triggered Windows package workflow runs Go tests, frontend checks/build, and the Wails NSIS package task. It does not upload installer artifacts or publish releases.
- The build task avoids `go mod tidy` and binding regeneration during packaging. It uses the existing checked-in dependency lockfiles and generated frontend bindings.

Hosted package generation and output checks are validated. Local installation, upgrade, rollback, and uninstall behavior still require manual verification. The smoke package remains unsigned and has no validated high-resolution application icon.

## Distribution components

1. **Agent Hub application** — the installed Wails desktop application.
2. **In-app update service** — checks release metadata, presents version/release notes, asks before downloading, and reports download progress.
3. **Independent update helper** — runs after the main application exits, validates the downloaded package, performs replacement/install work, and starts Agent Hub again only after success.
4. **Initial installer** — a standalone NSIS Windows installer for first installation and reinstall; repair/upgrade behavior still needs local verification.

The updater and installer must remain separate from the running application process. The initial Windows installer technology is NSIS, integrated through the pinned Wails v3.0.0 packaging tasks. The independent updater helper remains a separate, unimplemented component.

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

The selected release-signing design is 2-of-3 Ed25519 threshold verification. Two distinct active keys must sign the exact canonical release-manifest bytes. Trust-store updates are themselves threshold-signed, require a strictly increasing epoch, preserve revocation history, and cannot rebind an existing key ID to different public-key material. The verification foundation, offline release tooling, and standalone GitHub release retrieval layer are implemented. The tooling can generate encrypted Ed25519 keys, create canonical manifests from final build assets, add detached signatures independently, and verify the completed 2-of-3 signature set. The retrieval layer checks release metadata against the signed manifest, restricts HTTPS hosts and redirects, rejects unsigned payloads, and verifies streamed downloads before returning temporary files. Tests cover threshold enforcement, tampering, duplicate key material, revoked signers, trust rotation, asset integrity, key encryption, manifest generation, release metadata validation, and redirect restrictions. Production public keys have not yet been generated or embedded, and the current release workflow remains unsigned. See docs/release-signing-and-key-management.md for key custody and operational requirements.

## Resource and failure behavior

- Keep update checks user-initiated or low-frequency; do not perform background model inference or other unrelated work.
- Bound download size, timeouts, retries, and temporary disk usage.
- Do not download a second copy when a verified package for the same version is already present.
- Preserve user data and application configuration during install, repair, rollback, and uninstall.
- Never remove user Vaults, Projects, credentials, or other user-owned data as part of an application update.
- Record actionable update errors without logging credentials, signed URLs, or other secrets.

## Implementation sequence

1. Complete the Wails 3 Windows build audit and establish the packaging scaffold — implementation added; package workflow validation pending.
2. Select the initial Windows installer — NSIS with per-user default scope is implemented. Independent-helper signing and rollback mechanics remain to be designed.
3. Add reproducible Windows packaging and local install/repair/uninstall verification — packaging tasks and manual workflow are implemented; local install/upgrade/rollback/uninstall tests remain pending.
4. Add a tag-driven testing-release workflow that publishes unsigned prerelease packages to this repository's GitHub Releases — implemented; no tag has been pushed and no release has been published.
5. Add trusted release metadata and publisher signature verification — 2-of-3 Ed25519 verification, offline key generation/signing, canonical manifest tooling, and standalone GitHub release retrieval/download verification implemented; production key provisioning, release workflow signing, and updater integration remain outstanding.
6. Add the independent update helper and test interrupted, failed, and rollback scenarios — not implemented.
7. Review runtime footprint, startup time, package size, and Windows compatibility.

Until each step is implemented and tested, the corresponding capability must be described as planned rather than available.
