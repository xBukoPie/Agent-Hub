# Windows Packaging Foundation Implementation Plan

> **For agentic workers:** Implement task-by-task. Commit directly to `main`; do not create branches.

**Goal:** Establish a reproducible Windows desktop build and a first NSIS installer for Agent Hub using the pinned Wails 3.0.0 toolchain.

**Architecture:** Add the Wails 3 Taskfile/configuration scaffold using the exact v3.0.0 project conventions. Build the frontend and Go executable through Wails, then create a per-user NSIS installer. Add a manually triggered Windows packaging check; do not publish releases or retain installer copies as Actions artifacts in this milestone.

**Tech Stack:** Go 1.26, Wails 3.0.0, Taskfile runner embedded in Wails CLI, Node.js 24, Svelte 5, Vite, NSIS.

**Spec:** `docs/distribution-and-update-architecture.md`

## Global Constraints

- Keep all owner-directed changes on `main`; do not create branches.
- Preserve the existing Wails v3.0.0 dependency; do not upgrade Wails as part of packaging.
- Keep Windows x64 as the initial package target.
- Use NSIS, with per-user installation as the default (`INSTALL_SCOPE=user`).
- Keep normal Windows CI verification separate from packaging; package checks are manually triggered.
- Do not upload CI installer artifacts or publish GitHub Releases in this milestone.
- Do not embed credentials, signing keys, or certificate passwords in the repository.
- Do not claim the installer or update system is production-ready before local install, upgrade, uninstall, and data-preservation tests.
- Preserve application data under the user's existing app-data/config locations.
- Do not replace the existing tray icon with an unverified low-resolution app icon.

## Proposed Metadata Defaults

- Product name: `Agent Hub`.
- Executable name: `Agent-Hub.exe`.
- Initial version: `0.1.0`, matching the current frontend package version.
- Company/publisher display: `xBukoPie`.
- Product identifier: `io.github.xbukopie.agenthub`.
- Installer scope: per-user, installed under the user's LocalAppData Programs directory.

These are implementation defaults, not immutable legal or branding claims. The product identifier should be changed before the first public release if the owner prefers another stable namespace.

## Review Focus

- Wails CLI or Taskfile behavior differs from the pinned v3.0.0 example: keep the generated task interfaces aligned with v3.0.0, not current unpinned documentation.
- Binding generation or `go mod tidy` changes tracked files during a package: verify the working tree remains clean after CI packaging.
- No high-resolution app icon exists: build a clearly labeled smoke installer without a custom icon; do not use it as a public release.
- WebView2 is already installed or missing: installer should detect the runtime and invoke the official bootstrapper only when needed.
- User-level install and uninstall: do not require elevation or remove user data stored outside the install directory.

## File Map

- Create `Taskfile.yml`: root Wails task entry points and Windows platform dispatch.
- Create `build/Taskfile.yml`: frontend build, binding generation, common build tasks.
- Create `build/config.yml`: product metadata and Wails dev configuration.
- Create `build/windows/Taskfile.yml`: Windows x64 executable build and NSIS packaging.
- Create `build/windows/info.json`: Windows executable version metadata.
- Create `build/windows/wails.exe.manifest`: DPI awareness and execution-level manifest.
- Create `build/windows/nsis/project.nsi`: installer pages, per-user install path, shortcuts, WebView2 bootstrapper, uninstall behavior.
- Generate `build/windows/nsis/wails_tools.nsh` using Wails 3.0.0; do not hand-maintain generated macros.
- Create `.github/workflows/windows-package-check.yml`: manual-only packaging validation with no artifact upload.
- Modify `.gitignore` only if generated build output is not already excluded.
- Modify `README.md` and `docs/distribution-and-update-architecture.md`: explain the package command and distinguish smoke packaging from public releases.

## Implementation Tasks

### Task 1: Add the Wails 3.0.0 build scaffold

**Files:**
- Create: `Taskfile.yml`
- Create: `build/Taskfile.yml`
- Create: `build/config.yml`
- Create: `build/windows/Taskfile.yml`
- Create: `build/windows/info.json`
- Create: `build/windows/wails.exe.manifest`

**Interfaces:**
- Root tasks expose `build` and `package`, dispatching to `windows:build` and `windows:package`.
- Windows build produces `bin/Agent-Hub.exe`.
- Package accepts `INSTALL_SCOPE=user` and produces `bin/Agent-Hub-amd64-installer.exe`.
- Common frontend task builds `frontend/dist` before Go compilation, preserving the existing `//go:embed all:frontend/dist` contract.
- Keep binding generation consistent with the existing Wails runtime and current generated bindings.

- [ ] Add the scaffold using the Wails v3.0.0 example conventions, adapted to the existing app (do not run `wails3 init` over the existing repository).
- [ ] Add a metadata consistency check for the configured app version and product name if it can be implemented without introducing a new dependency.
- [ ] Verify the expected Wails task names and flags against the v3.0.0 source.
- [ ] Commit as `Add Wails Windows build configuration`.

### Task 2: Add the NSIS installer definition

**Files:**
- Create: `build/windows/nsis/project.nsi`
- Generated: `build/windows/nsis/wails_tools.nsh`
- Modify: `build/windows/Taskfile.yml`

**Interfaces:**
- Installer is a normal NSIS wizard with welcome, directory selection, install progress, finish, and uninstall pages.
- Default scope is per-user and does not request administrator privileges.
- Install application files only under the chosen application install directory.
- Create Start Menu and optional Desktop shortcuts.
- Detect WebView2 and run the Wails-generated official bootstrapper only when required.
- Uninstall removes application files and shortcuts, not Agent Hub's user data, Vaults, Projects, credentials, or configuration.
- Until a suitable app icon is supplied and validated, use the generic smoke-package icon and clearly mark the installer as non-release output.

- [ ] Write and review the NSIS definition against the Wails v3.0.0 macros.
- [ ] Generate the helper include and bootstrapper through Wails CLI during packaging.
- [ ] Verify the installer command uses `INSTALL_SCOPE=user`.
- [ ] Commit as `Add per-user NSIS installer`.

### Task 3: Add manual Windows package validation

**Files:**
- Create: `.github/workflows/windows-package-check.yml`

**Interfaces:**
- Trigger: `workflow_dispatch` only.
- Runner: `windows-latest`.
- Install Go from `go.mod`, Node.js 24, Wails CLI v3.0.0, and NSIS.
- Run the repository's frontend checks, Go tests, and Wails NSIS package command.
- Assert the expected executable and installer files exist and are non-empty.
- Do not upload either file as an Actions artifact and do not create a GitHub Release.

- [ ] Add the manually triggered workflow with minimal permissions (`contents: read`).
- [ ] Run the workflow and inspect every job step and generated package.
- [ ] Confirm no installer artifact was uploaded and no release was created.
- [ ] Commit as `Add manual Windows packaging validation`.

### Task 4: Document the packaging boundary

**Files:**
- Modify: `README.md`
- Modify: `docs/distribution-and-update-architecture.md`

- [ ] Document local build/package commands and required NSIS tooling.
- [ ] State that the current installer is a smoke package pending icon, signing, local installation, upgrade, rollback, and uninstall validation.
- [ ] Keep GitHub Releases, release automation, and the independent updater marked as planned.
- [ ] Run `go test ./...`, `npm ci`, `npm run check`, and `npm run build` in Windows CI.
- [ ] Inspect the final commit and workflow evidence before reporting status.
