<#
.SYNOPSIS
    Provisions the ONNX Runtime shared library (onnxruntime.dll) for Lily.

.DESCRIPTION
    Downloads the pinned ONNX Runtime release archive, verifies its SHA-256,
    extracts only onnxruntime.dll into the destination directory and verifies
    the result. The destination (third_party/onnxruntime/win-x64 by default)
    is gitignored: native binaries are not committed to the repository.

    Idempotent: if onnxruntime.dll is already present with the pinned size and
    SHA-256, the script exits 0 without downloading anything.

.PARAMETER Version
    ONNX Runtime version. Only versions with pinned checksums are accepted;
    bump the version and checksums together with onnxruntime_go (ADR-0005).

.PARAMETER Destination
    Destination directory for onnxruntime.dll. Relative paths resolve from the
    repository root. Default: third_party/onnxruntime/win-x64.

.PARAMETER CacheDir
    Directory used to cache the release archive. Defaults to a folder under the
    OS temp directory.

.PARAMETER Url
    Release archive URL. Defaults to the official GitHub release asset for Version.

.PARAMETER Force
    Re-download and re-extract even when the destination DLL is already valid.

.EXAMPLE
    powershell -NoProfile -ExecutionPolicy Bypass -File scripts/fetch-onnxruntime.ps1
#>
[CmdletBinding()]
param(
    [string]$Version = '1.31.1',
    [string]$Destination = '',
    [string]$CacheDir = '',
    [string]$Url = '',
    [switch]$Force
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

# Pinned per version (zip and extracted DLL). Keep in sync with ADR-0005.
$Pinned = @{
    '1.31.1' = @{
        ZipSha256 = '5869e26bb25314375f2d5ef1877e3ea06b1543d6c710e6e4a1ec2f7177ab4b2c'
        DllSha256 = 'cb2fa518b18356617f6f9f460c012501da2819ec7e5c1d80bd8f5de20492db0c'
        DllSize   = 17253728
    }
}

function Get-Sha256 {
    param([Parameter(Mandatory = $true)][string]$Path)
    return (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToLowerInvariant()
}

function Test-ValidFile {
    param(
        [Parameter(Mandatory = $true)][string]$Path,
        [Parameter(Mandatory = $true)][string]$Sha256,
        [long]$Size = -1
    )
    if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) { return $false }
    if ($Size -ge 0 -and (Get-Item -LiteralPath $Path).Length -ne $Size) { return $false }
    return ((Get-Sha256 -Path $Path) -eq $Sha256)
}

try {
    if ($Version -notmatch '^\d+\.\d+\.\d+$') {
        throw "Unsupported ONNX Runtime version '$Version' (expected X.Y.Z)."
    }
    if (-not $Pinned.ContainsKey($Version)) {
        throw "No pinned checksums for ONNX Runtime $Version. Add them to the pinned table in scripts/fetch-onnxruntime.ps1 (see ADR-0005)."
    }
    $expected = $Pinned[$Version]

    $repoRoot = Split-Path -Parent $PSScriptRoot
    if (-not $Destination) {
        $Destination = Join-Path $repoRoot 'third_party\onnxruntime\win-x64'
    } elseif (-not [System.IO.Path]::IsPathRooted($Destination)) {
        $Destination = Join-Path $repoRoot $Destination
    }
    if (-not $CacheDir) {
        $CacheDir = Join-Path ([System.IO.Path]::GetTempPath()) 'lily-onnxruntime-cache'
    }
    if (-not $Url) {
        $Url = "https://github.com/microsoft/onnxruntime/releases/download/v$Version/onnxruntime-win-x64-$Version.zip"
    }

    $dllPath = Join-Path $Destination 'onnxruntime.dll'

    if (-not $Force -and (Test-ValidFile -Path $dllPath -Sha256 $expected.DllSha256 -Size $expected.DllSize)) {
        Write-Host "ONNX Runtime $Version already provisioned: $dllPath ($($expected.DllSize) bytes, sha256 $($expected.DllSha256))"
        exit 0
    }

    New-Item -ItemType Directory -Path $CacheDir -Force | Out-Null
    New-Item -ItemType Directory -Path $Destination -Force | Out-Null

    $zipPath = Join-Path $CacheDir "onnxruntime-win-x64-$Version.zip"
    if ($Force -or -not (Test-ValidFile -Path $zipPath -Sha256 $expected.ZipSha256)) {
        if (Test-Path -LiteralPath $zipPath) { Remove-Item -LiteralPath $zipPath -Force }
        $partPath = "$zipPath.part"
        if (Test-Path -LiteralPath $partPath) { Remove-Item -LiteralPath $partPath -Force }

        Write-Host "Downloading $Url"
        [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
        $previousProgress = $ProgressPreference
        $ProgressPreference = 'SilentlyContinue'
        try {
            $downloaded = $false
            for ($attempt = 1; $attempt -le 3 -and -not $downloaded; $attempt++) {
                try {
                    Invoke-WebRequest -UseBasicParsing -Uri $Url -OutFile $partPath
                    $downloaded = $true
                } catch {
                    if (Test-Path -LiteralPath $partPath) { Remove-Item -LiteralPath $partPath -Force }
                    if ($attempt -ge 3) { throw }
                    Write-Host "Download failed (attempt $attempt of 3), retrying..."
                    Start-Sleep -Seconds (2 * $attempt)
                }
            }
        } finally {
            $ProgressPreference = $previousProgress
        }

        $actualZipSha = Get-Sha256 -Path $partPath
        if ($actualZipSha -ne $expected.ZipSha256) {
            Remove-Item -LiteralPath $partPath -Force
            throw "SHA-256 mismatch for $Url (expected $($expected.ZipSha256), got $actualZipSha)."
        }
        Move-Item -LiteralPath $partPath -Destination $zipPath -Force
    } else {
        Write-Host "Using cached archive: $zipPath"
    }

    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $entryName = "onnxruntime-win-x64-$Version/lib/onnxruntime.dll"
    $tempDll = Join-Path $Destination 'onnxruntime.dll.tmp'
    if (Test-Path -LiteralPath $tempDll) { Remove-Item -LiteralPath $tempDll -Force }

    $zip = [System.IO.Compression.ZipFile]::OpenRead($zipPath)
    try {
        $entry = $zip.Entries | Where-Object { $_.FullName -eq $entryName } | Select-Object -First 1
        if (-not $entry) {
            throw "Archive $zipPath does not contain $entryName."
        }
        [System.IO.Compression.ZipFileExtensions]::ExtractToFile($entry, $tempDll, $true)
    } finally {
        $zip.Dispose()
    }

    $tmpSize = (Get-Item -LiteralPath $tempDll).Length
    $tmpSha = Get-Sha256 -Path $tempDll
    if ($tmpSize -ne $expected.DllSize -or $tmpSha -ne $expected.DllSha256) {
        Remove-Item -LiteralPath $tempDll -Force -ErrorAction SilentlyContinue
        throw "Extracted onnxruntime.dll failed verification (size $tmpSize, sha256 $tmpSha)."
    }

    Move-Item -LiteralPath $tempDll -Destination $dllPath -Force
    if (-not (Test-ValidFile -Path $dllPath -Sha256 $expected.DllSha256 -Size $expected.DllSize)) {
        throw "Final verification failed for $dllPath."
    }

    Write-Host "Provisioned ONNX Runtime ${Version}: $dllPath ($($expected.DllSize) bytes, sha256 $($expected.DllSha256))"
    exit 0
} catch {
    [Console]::Error.WriteLine("ERROR: $($_.Exception.Message)")
    exit 1
}
