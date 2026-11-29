# Installs the cloudcosttree CLI on Windows: downloads the release binary
# matching your CPU from github.com/rulssss/cloudcosttree/releases into a
# folder you own (no Administrator prompt), and adds that folder to your
# User PATH if it isn't there already, so `cloudcosttree` works in a fresh
# terminal right after this finishes.
#
# Usage (PowerShell):
#
#   irm https://cloudcosttree.com/install.ps1 | iex
#
# Override the install directory by setting the env var first, in a
# separate line — not as `$env:X = ...; irm ... | iex` on one line, which
# works fine in PowerShell (unlike POSIX sh, PowerShell *does* share env
# vars across a `;`-separated pipeline in the same session) but is kept as
# two lines here for clarity:
#
#   $env:CLOUDCOSTTREE_INSTALL_DIR = "C:\tools\cloudcosttree"
#   irm https://cloudcosttree.com/install.ps1 | iex

$ErrorActionPreference = "Stop"

$repo = "rulssss/cloudcosttree"
$binName = "cloudcosttree.exe"

$installDir = $env:CLOUDCOSTTREE_INSTALL_DIR
if (-not $installDir) {
  $installDir = Join-Path $env:LOCALAPPDATA "cloudcosttree\bin"
}

$arch = $env:PROCESSOR_ARCHITECTURE
switch -Wildcard ($arch) {
  "AMD64" { $archName = "amd64" }
  "ARM64" { $archName = "arm64" }
  default {
    Write-Error "Unsupported architecture '$arch'. Download a binary manually from https://github.com/$repo/releases"
    exit 1
  }
}

$asset = "cloudcosttree-windows-$archName.exe"

# Resolve the latest release's tag once, so the binary and checksums.txt
# below are guaranteed to come from the same release.
$tag = (Invoke-RestMethod -Uri "https://api.github.com/repos/$repo/releases/latest" -UseBasicParsing).tag_name
if (-not $tag) {
  Write-Error "Could not determine the latest cloudcosttree release."
  exit 1
}
$base = "https://github.com/$repo/releases/download/$tag"

$tmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("cloudcosttree-" + [System.Guid]::NewGuid())
New-Item -ItemType Directory -Force -Path $tmpDir | Out-Null
try {
  $tmpFile = Join-Path $tmpDir $asset
  $sumsFile = Join-Path $tmpDir "checksums.txt"

  Write-Host "Downloading $asset ($tag)..."
  Invoke-WebRequest -Uri "$base/$asset" -OutFile $tmpFile -UseBasicParsing
  Invoke-WebRequest -Uri "$base/checksums.txt" -OutFile $sumsFile -UseBasicParsing

  # Verify the binary against the release's checksums.txt before installing
  # anything. A missing entry fails exactly like a mismatch.
  $expected = $null
  foreach ($line in Get-Content $sumsFile) {
    $parts = $line.Trim() -split "\s+", 2
    if ($parts.Count -eq 2 -and $parts[1].TrimStart("*") -eq $asset) { $expected = $parts[0].ToLower() }
  }
  $actual = (Get-FileHash -Algorithm SHA256 -Path $tmpFile).Hash.ToLower()
  if (-not $expected -or $expected -ne $actual) {
    Write-Error "SHA-256 checksum verification failed for $asset; not installing it. Expected: $expected Actual: $actual"
    exit 1
  }
  Write-Host "SHA-256 checksum verified."

  New-Item -ItemType Directory -Force -Path $installDir | Out-Null
  $target = Join-Path $installDir $binName
  Move-Item -Force -Path $tmpFile -Destination $target
} finally {
  Remove-Item -Recurse -Force -Path $tmpDir -ErrorAction SilentlyContinue
}

Write-Host "Installed cloudcosttree to $target"

# Add installDir to the current *User*'s PATH (no admin rights needed,
# unlike modifying the System PATH) if it isn't already there.
$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
if ($userPath -split ";" -notcontains $installDir) {
  $newPath = if ($userPath) { "$userPath;$installDir" } else { $installDir }
  [Environment]::SetEnvironmentVariable("Path", $newPath, "User")
  Write-Host "Added $installDir to your User PATH."
  Write-Host ""
  Write-Host "Open a new terminal to use it, or run this to use it right now:"
  Write-Host "  `$env:Path = `"$installDir;`$env:Path`""
}

Write-Host ""
& $target --help | Select-Object -First 3
Write-Host ""
Write-Host "Done. Run 'cloudcosttree --help' to get started."
