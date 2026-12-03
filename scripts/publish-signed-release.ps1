param(
  [Parameter(Mandatory = $true)][ValidatePattern('^v\d+\.\d+\.\d+$')][string]$Tag,
  [Parameter(Mandatory = $true)][string]$ManifestPath,
  [Parameter(Mandatory = $true)][string]$SignaturesPath,
  [Parameter(Mandatory = $true)][string]$KeyringPath,
  [string]$AssetDirectory = ".\bin",
  [string]$NotesPath = ""
)

$ErrorActionPreference = "Stop"
$repo = "xBukoPie/Agent-Hub"
$version = $Tag.Substring(1)

if (-not (Get-Command gh -ErrorAction SilentlyContinue)) {
  throw "GitHub CLI (gh) is required."
}
gh auth status --hostname github.com
if ($LASTEXITCODE -ne 0) { throw "Authenticate GitHub CLI before publishing." }

$tagCommit = git rev-parse "$Tag^{commit}"
if ($LASTEXITCODE -ne 0) { throw "Tag '$Tag' does not exist locally." }
$headCommit = git rev-parse HEAD
if ($LASTEXITCODE -ne 0 -or $tagCommit -ne $headCommit) {
  throw "Check out the exact tagged commit before publishing. HEAD must equal the tag commit."
}

$package = Get-Content ".\frontend\package.json" -Raw | ConvertFrom-Json
$config = Get-Content ".\build\config.yml" -Raw
$versionMatch = [regex]::Match($config, '(?m)^\s+version:\s*[''"]?(\d+\.\d+\.\d+)[''"]?\s*$')
$windowsInfo = Get-Content ".\build\windows\info.json" -Raw | ConvertFrom-Json
if ($package.version -ne $version -or -not $versionMatch.Success -or $versionMatch.Groups[1].Value -ne $version -or $windowsInfo.fixed.file_version -ne $version) {
  throw "Tag version $version does not match all application/package version sources."
}

$embeddedKeyring = [IO.File]::ReadAllText((Resolve-Path ".\internal\releaseclient\trusted-keys.json"))
$suppliedKeyring = [IO.File]::ReadAllText((Resolve-Path $KeyringPath))
if ($embeddedKeyring.Trim() -ne $suppliedKeyring.Trim()) {
  throw "The supplied trust keyring does not exactly match the public trust root embedded in this source tree."
}
$keyring = $suppliedKeyring | ConvertFrom-Json
if ($keyring.epoch -lt 1 -or $keyring.keys.Count -ne 3) {
  throw "Exactly three provisioned public signing keys and a nonzero epoch are required."
}

$manifestFile = (Resolve-Path $ManifestPath).Path
$signatureFile = (Resolve-Path $SignaturesPath).Path
if ([IO.Path]::GetFileName($manifestFile) -cne "release-manifest.json") {
  throw "Manifest must be named release-manifest.json so the updater can locate it."
}
if ([IO.Path]::GetFileName($signatureFile) -cne "release-manifest.signatures.json") {
  throw "Signature set must be named release-manifest.signatures.json so the updater can locate it."
}
$manifest = Get-Content $manifestFile -Raw | ConvertFrom-Json
if ($manifest.version -ne $version -or $manifest.channel -ne "stable") {
  throw "The signed manifest must match tag $Tag and use the stable channel."
}

$requiredAssets = @("Agent-Hub.exe", "Agent-Hub-update.exe", "Agent-Hub-amd64-installer.exe")
$manifestNames = @($manifest.assets | ForEach-Object { $_.name })
foreach ($required in $requiredAssets) {
  if ($required -notin $manifestNames) { throw "The signed manifest is missing required payload '$required'." }
}
if ($manifestNames.Count -ne ($manifestNames | Select-Object -Unique).Count) {
  throw "The signed manifest contains duplicate asset names."
}

$assetPaths = @()
foreach ($asset in $manifest.assets) {
  if ($asset.name -notmatch '^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$') {
    throw "Unsafe manifest asset filename '$($asset.name)'."
  }
  $assetPath = Join-Path (Resolve-Path $AssetDirectory).Path $asset.name
  if (-not (Test-Path -LiteralPath $assetPath -PathType Leaf)) {
    throw "Manifest asset is missing: $assetPath"
  }
  $file = Get-Item -LiteralPath $assetPath
  if (($file.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0) {
    throw "Reparse-point release asset is not allowed: $($asset.name)"
  }
  if ($file.Length -ne [int64]$asset.size) { throw "Size mismatch for $($asset.name)." }
  $hash = (Get-FileHash -LiteralPath $assetPath -Algorithm SHA256).Hash.ToLowerInvariant()
  if ($hash -cne $asset.sha256) { throw "SHA-256 mismatch for $($asset.name)." }
  $assetPaths += $assetPath
}

go run ./cmd/releasekey verify --manifest $manifestFile --signatures $signatureFile --keyring (Resolve-Path $KeyringPath).Path
if ($LASTEXITCODE -ne 0) { throw "The 2-of-3 release signature verification failed." }

$existing = gh release view $Tag --repo $repo 2>$null
if ($LASTEXITCODE -eq 0) { throw "Release $Tag already exists. Releases are immutable; use a new version tag." }

$uploadFiles = @($assetPaths) + @($manifestFile, $signatureFile)
if ([string]::IsNullOrWhiteSpace($NotesPath)) {
  $notes = Join-Path $env:TEMP ("agenthub-release-notes-" + [guid]::NewGuid().ToString("N") + ".md")
  @"
Agent Hub $Tag — signed stable release

Publisher authenticity: 2-of-3 Ed25519 signatures verified.
All downloadable payloads are listed in the signed release manifest.
The application verifies publisher signatures and SHA-256 digests before installation.
"@ | Set-Content -LiteralPath $notes -Encoding utf8
  $NotesPath = $notes
}

gh release create $Tag @uploadFiles --repo $repo --title "Agent Hub $Tag" --notes-file $NotesPath --verify-tag --latest
if ($LASTEXITCODE -ne 0) { throw "GitHub Release publication failed." }

Write-Host "Published verified signed stable release $Tag to $repo."
