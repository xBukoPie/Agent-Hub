# Tag-Driven Windows Testing Release Plan

> Implement directly on `main`; do not create branches. A release is published only when the repository owner pushes an explicit version tag.

**Goal:** Publish reproducible Windows x64 testing packages to the main Agent Hub GitHub repository without adding ordinary CI artifacts or a separate release repository.

**Architecture:** Add a tag-triggered GitHub Actions workflow. It validates that the tag, frontend package version, Wails product version, and Windows executable metadata all match. It builds the existing per-user NSIS installer, generates SHA-256 checksums, and publishes the executable, installer, and checksum file as a GitHub **prerelease**. It does not upload Actions artifacts.

**Safety boundary:** The current package is unsigned and has no validated high-resolution application icon. The workflow must label every published release as an unsigned testing prerelease. It must not claim publisher authenticity, and it must not be treated as a production updater source.

## Files

- Create `.github/workflows/windows-testing-release.yml`.
- Update `README.md` with the explicit version-tag release procedure and unsigned-testing warning.
- Update `docs/distribution-and-update-architecture.md` to distinguish the implemented testing-release path from the still-unimplemented production release/signing/update system.

## Workflow requirements

1. Trigger only on pushed tags matching `v*`.
2. Grant only `contents: write` for publishing; do not use repository secrets other than the automatically provided `GITHUB_TOKEN`.
3. Require a strict `vMAJOR.MINOR.PATCH` tag and exact equality with:
   - `frontend/package.json` version
   - `build/config.yml` product version
   - `build/windows/info.json` file version
4. Run Go tests, install Node.js 24, validate pinned Wails CLI v3.0.0, and run the Wails packaging task. The packaging task performs the frontend dependency installation, Svelte/TypeScript check, frontend build, Windows executable build, and NSIS packaging.
5. Verify the executable and installer exist and are non-empty.
6. Generate SHA-256 checksums for both package files.
7. Publish both packages and checksum file as a GitHub prerelease with a clear unsigned/testing warning.
8. Do not upload Actions artifacts, create a separate release repository, publish a stable/latest release, or execute the installer.
9. Fail closed on any version mismatch or missing package.

## Verification

- [x] Review the workflow trigger, permissions, version checks, package commands, and release command.
- [x] Commit the tag-only workflow and update the README and distribution architecture.
- [ ] Confirm the normal repository verification workflow passes for the final commit.
- [ ] Exercise the release workflow only after the owner explicitly pushes a matching version tag; no tag or release is created in this implementation.
- [ ] Local installation, upgrade, rollback, uninstall, signing, and custom-icon validation remain separate follow-up work.
