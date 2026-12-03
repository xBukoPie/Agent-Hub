param(
  [string]$ExecutablePath = ".\bin\Agent-Hub.exe",
  [string]$HelperPath = ".\bin\Agent-Hub-update.exe",
  [string]$InstallerPath = ".\bin\Agent-Hub-amd64-installer.exe",
  [ValidateRange(5, 180)][int]$StartupTimeoutSeconds = 60
)

$ErrorActionPreference = "Stop"

function Get-FileSizeBytes([string]$Path) {
  if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) { return $null }
  return (Get-Item -LiteralPath $Path).Length
}

$executable = (Resolve-Path -LiteralPath $ExecutablePath).Path
$helperBytes = Get-FileSizeBytes $HelperPath
$installerBytes = Get-FileSizeBytes $InstallerPath
$executableBytes = Get-FileSizeBytes $executable

$process = $null
$startupWatch = [Diagnostics.Stopwatch]::StartNew()
try {
  $process = Start-Process -FilePath $executable -WorkingDirectory (Split-Path -Parent $executable) -PassThru
  $windowReady = $false
  while ($startupWatch.Elapsed.TotalSeconds -lt $StartupTimeoutSeconds) {
    $process.Refresh()
    if ($process.HasExited) {
      throw "Agent Hub exited before its main window became available (exit code $($process.ExitCode))."
    }
    if ($process.MainWindowHandle -ne 0) {
      $windowReady = $true
      break
    }
    Start-Sleep -Milliseconds 100
  }
  if (-not $windowReady) {
    throw "Agent Hub did not expose a main window within $StartupTimeoutSeconds seconds."
  }
  $startupWatch.Stop()
  Start-Sleep -Seconds 5
  $process.Refresh()
  $workingSetMiB = [Math]::Round($process.WorkingSet64 / 1MB, 1)

  [pscustomobject]@{
    ExecutableBytes = $executableBytes
    HelperBytes = $helperBytes
    InstallerBytes = $installerBytes
    ProcessStartupMilliseconds = $startupWatch.ElapsedMilliseconds
    MainProcessWorkingSetMiB = $workingSetMiB
    MeasurementNote = "Working set covers Agent-Hub.exe only, not WebView2 child processes. Run on the target device after a cold start."
  } | Format-List
}
finally {
  if ($process -and -not $process.HasExited) {
    Stop-Process -Id $process.Id -Force -ErrorAction SilentlyContinue
  }
}
