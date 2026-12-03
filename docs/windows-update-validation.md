# Windows Distribution Validation Checklist

This checklist is a release gate, not a claim that these tests have already passed. Run it on a Windows 10/11 x64 machine using the exact signed release candidate. Do not use real Vaults or credentials during destructive rollback tests; use disposable test data.

## Hosted checks

- [ ] Windows CI: \`go test ./...\`
- [ ] Frontend: \`npm ci\`, \`npm run check\`, and \`npm run build\`
- [ ] Windows package workflow builds \`Agent-Hub.exe\`, \`Agent-Hub-update.exe\`, and the NSIS installer.
- [ ] Installer contains both executables and has the expected per-user default scope.
- [ ] Signed release publishing script validates the embedded three-key trust root, 2-of-3 signatures, every asset size, and every SHA-256 digest.

## Clean install and data preservation

1. Install the per-user NSIS package into the default location.
2. Confirm the Start Menu shortcut launches Agent Hub.
3. Confirm \`Agent-Hub-update.exe\` is installed beside \`Agent-Hub.exe\`.
4. Create disposable Projects, Vault registrations, conversations, and credentials.
5. Close and reopen the app; confirm those records persist.
6. Confirm uninstall removes application files and shortcuts but leaves AppData and user-owned Vault folders intact.

## Update and rollback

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
- [ ] Run `scripts/measure-windows-runtime.ps1` after a cold start and record startup time, main-process working set, app executable size, helper size, and installer size. The script does not include WebView2 child-process memory.
- [ ] Confirm no updater request occurs until the user explicitly checks.
- [ ] Confirm stable update checks fail closed when the embedded trust root is unprovisioned.
- [ ] Confirm unsigned testing prereleases are never offered as stable updates.

## Local performance measurement

From the repository root, after building the Windows package and closing any existing Agent Hub instance, run:

```powershell
.\scripts\measure-windows-runtime.ps1
```

The script launches the built app, measures time until its main window handle is available, samples the main process working set after five seconds, reports the three package sizes, and closes only the process it launched. It does not measure WebView2 child processes or substitute for testing on the target low-end device.

## Current blockers

- Production keys have not been provisioned. The embedded trust file intentionally has no active keys, so a trusted stable release cannot yet be checked or installed.
- Local Windows install, upgrade, failure, rollback, startup-acknowledgement, and uninstall tests require a real Windows desktop and have not been represented as passed by hosted compilation.
