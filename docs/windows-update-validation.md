# Windows Distribution Validation Checklist

This checklist is a release gate, not a claim that these tests have already passed. Run it on a Windows 10/11 x64 machine using the exact signed release candidate. Do not use real Vaults or credentials during destructive rollback tests; use disposable test data.

## Hosted checks

- [ ] Windows CI: `go test ./...`
- [ ] Frontend: `npm ci`, `npm run check`, and `npm run build`
- [ ] Windows package workflow builds `Agent-Hub.exe`, `Agent-Hub-update.exe`, and the NSIS installer.
- [ ] Installer contains both executables and has the expected per-user default scope.
- [ ] Signed release publishing script validates the embedded three-key trust root, 2-of-3 signatures, every asset size, and every SHA-256 digest.

## CMD: local source and automated checks

Open **Command Prompt (cmd.exe)**, change to the directory where you cloned Agent Hub, and run these commands. Replace the example directory with your actual clone path.

```bat
cd /d C:\\path\\to\\Agent-Hub
git status --short --branch
git pull --ff-only origin main
go version
node --version
npm --version
go test ./...
pushd frontend
npm ci
npm run check
npm run build
popd
node scripts/check-package-metadata.mjs
go run ./cmd/releasekey help
```

Requirements: Go 1.26 or newer compatible with the repository's `go.mod`, Node.js 24, and npm. If a command fails, stop and record its complete output rather than continuing as if the check passed.

## CMD: build the Windows package

The package build additionally requires the Wails v3.0.0 CLI and NSIS. Install/configure those prerequisites before running:

```bat
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0
set "PATH=%PATH%;%USERPROFILE%\\go\\bin"
wails3 package GOOS=windows INSTALL_SCOPE=user
```

After a successful package build, confirm the three files exist:

```bat
dir bin\\Agent-Hub.exe
dir bin\\Agent-Hub-update.exe
dir bin\\Agent-Hub-amd64-installer.exe
```

The hosted package workflow is the verified reference for the package command and required build environment. If your local Wails/NSIS setup differs, do not interpret a local packaging failure as proof that the source tests failed.

## Clean install and data preservation

1. Install the per-user NSIS package into the default location.
2. Confirm the Start Menu shortcut launches Agent Hub.
3. Confirm `Agent-Hub-update.exe` is installed beside `Agent-Hub.exe`.
4. Create disposable Projects, Vault registrations, conversations, and credentials.
5. Close and reopen the app; confirm those records persist.
6. Confirm uninstall removes application files and shortcuts but leaves AppData and user-owned Vault folders intact.

## Desktop review: Phases 3, 7, and 8

Use the installed or locally built application and record pass/fail plus observations for each item.

### Phase 3 — Unified workspace

- [ ] Main window opens without blank screens, layout breakage, or persistent loading indicators.
- [ ] Chat works with a connected provider and handles provider errors clearly.
- [ ] Project selection persists when reopening the same conversation.
- [ ] Project switching clears stale Knowledge query/retrieval state.
- [ ] Navigation, dialogs, scrolling, and window resizing behave correctly.

### Phase 7 — Integrations

- [ ] Add, edit, connect, disconnect, refresh, and remove a local stdio MCP server.
- [ ] Connection status and discovered tools/resources/prompts match the actual server state.
- [ ] A tool remains denied until explicitly granted to the selected agent.
- [ ] A tool call requiring approval waits for approval and cannot execute before it.
- [ ] Disconnecting a server removes its tools and stops active calls.
- [ ] CLI discovery lists installed supported CLIs without unexpectedly executing them.

### Phase 8 — Workflow automation

- [ ] Create, edit, reorder, run, cancel, and delete a sequential workflow.
- [ ] Review workflow history and step outputs.
- [ ] Confirm provider consent and tool approvals still require explicit action.
- [ ] Configure a test schedule and verify its displayed timezone/next run.
- [ ] If testing background mode, verify tray reopen/quit behavior and that quitting stops background execution.
- [ ] Confirm overlapping scheduled runs are skipped and interrupted runs are not automatically retried.

## Update and rollback

These tests require a provisioned production trust root and two independent signing custodians. Do not attempt to bypass the unprovisioned trust root.

1. Install a previous signed stable version.
2. Publish a newer signed stable release using two independent custodians.
3. Open Settings → Application updates and check for updates.
4. Confirm the version, release notes, installer size, progress, speed, and ETA are displayed.
5. Start the update and confirm the main app exits before the helper runs NSIS.
6. Confirm the new app opens and the frontend sends its startup acknowledgement.
7. Confirm the rollback directory is removed only after acknowledgement.
8. Repeat with a deliberately invalid installer digest and confirm the helper refuses execution.
9. Repeat with an installer that exits unsuccessfully and confirm the previous installation is restored and relaunched.
10. Repeat with a build that cannot acknowledge startup and confirm the 120-second timeout restores the previous version.
11. Confirm Projects, Vaults, conversations, and credentials remain unchanged after both successful upgrade and rollback.

## Compatibility and performance

- [ ] Test on a standard, non-administrator Windows account.
- [ ] Test a machine with WebView2 already installed and one without it.
- [ ] Run the runtime measurement script after a cold start and record startup time, main-process working set, app executable size, helper size, and installer size. The script does not include WebView2 child-process memory.
- [ ] Confirm no updater request occurs until the user explicitly checks.
- [ ] Confirm stable update checks fail closed when the embedded trust root is unprovisioned.
- [ ] Confirm unsigned testing prereleases are never offered as stable updates.

From CMD, run the PowerShell measurement script after building the package and closing any existing Agent Hub instance:

```bat
powershell -NoProfile -ExecutionPolicy Bypass -File .\\scripts\\measure-windows-runtime.ps1
```

The script launches the built app, measures time until its main window handle is available, samples the main process working set after five seconds, reports the three package sizes, and closes only the process it launched. It does not measure WebView2 child processes or substitute for testing on the target low-end device.

## Current blockers

- Production keys have not been provisioned. The embedded trust file intentionally has no active keys, so a trusted stable release cannot yet be checked or installed.
- Local Windows install, upgrade, failure, rollback, startup-acknowledgement, uninstall, and desktop behavior tests require a real Windows desktop and have not been represented as passed by hosted compilation.
