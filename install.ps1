$ErrorActionPreference = "Stop"

$Repo = if ($env:CARRYON_REPO) { $env:CARRYON_REPO } else { "arjunprakash027/carryon" }
$Version = if ($env:CARRYON_VERSION) { $env:CARRYON_VERSION } else { "latest" }
$InstallDir = if ($env:CARRYON_INSTALL_DIR) { $env:CARRYON_INSTALL_DIR } else { Join-Path $env:USERPROFILE ".local\bin" }

$Arch = switch ($env:PROCESSOR_ARCHITECTURE) {
  "AMD64" { "amd64" }
  "ARM64" { "arm64" }
  default { throw "carryon install: unsupported architecture: $env:PROCESSOR_ARCHITECTURE" }
}

$Headers = @{ "User-Agent" = "carryon-installer" }

if ($Version -eq "latest") {
  $Tag = $null
  try {
    $Rel = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -Headers $Headers
    $Tag = $Rel.tag_name
  } catch {
    $Rels = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases?per_page=1" -Headers $Headers
    if ($Rels -and $Rels.Count -gt 0) {
      $Tag = $Rels[0].tag_name
    }
  }
  if (-not $Tag) {
    throw "carryon install: failed to resolve latest release tag for $Repo"
  }
} else {
  $Tag = $Version
}

$Ver = $Tag.TrimStart("v")
$Archive = "carryon_${Ver}_windows_${Arch}.zip"
$Checksums = "checksums.txt"
$BaseUrl = "https://github.com/$Repo/releases/download/$Tag"

$TmpDir = Join-Path $env:TEMP ("carryon-install-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $TmpDir | Out-Null

try {
  $ArchivePath = Join-Path $TmpDir $Archive
  $ChecksumsPath = Join-Path $TmpDir $Checksums

  Invoke-WebRequest -Uri "$BaseUrl/$Archive" -OutFile $ArchivePath -UseBasicParsing
  Invoke-WebRequest -Uri "$BaseUrl/$Checksums" -OutFile $ChecksumsPath -UseBasicParsing

  $ExpectedSha = $null
  foreach ($Line in Get-Content $ChecksumsPath) {
    $Parts = $Line -split "\s+"
    if ($Parts.Length -ge 2 -and $Parts[1] -eq $Archive) {
      $ExpectedSha = $Parts[0].ToLowerInvariant()
      break
    }
  }
  if (-not $ExpectedSha) {
    throw "carryon install: checksum entry for $Archive not found in $Checksums"
  }

  $ActualSha = (Get-FileHash -Path $ArchivePath -Algorithm SHA256).Hash.ToLowerInvariant()
  if ($ActualSha -ne $ExpectedSha) {
    throw "carryon install: checksum mismatch (got $ActualSha, expected $ExpectedSha)"
  }

  $ExtractDir = Join-Path $TmpDir "extracted"
  Expand-Archive -Path $ArchivePath -DestinationPath $ExtractDir -Force

  New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
  Copy-Item -Path (Join-Path $ExtractDir "carryon.exe") -Destination (Join-Path $InstallDir "carryon.exe") -Force

  $UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
  if (-not $UserPath) { $UserPath = "" }
  $PathEntries = $UserPath -split ";" | Where-Object { $_ -ne "" }
  if ($PathEntries -notcontains $InstallDir) {
    $NewPath = ($PathEntries + $InstallDir) -join ";"
    [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
    Write-Output "Added $InstallDir to your user PATH. Open a new terminal to run 'carryon' directly."
  }

  Write-Output "Installed carryon $Tag to $(Join-Path $InstallDir 'carryon.exe')"
} finally {
  Remove-Item -Recurse -Force $TmpDir -ErrorAction SilentlyContinue
}
