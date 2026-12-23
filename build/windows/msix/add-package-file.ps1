[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$Package,
    [Parameter(Mandatory = $true)][string]$Output,
    [Parameter(Mandatory = $true)][string]$File,
    [string]$Name = '',
    [switch]$RemoveInput
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Find-MakeAppx {
    $command = Get-Command makeappx.exe -ErrorAction SilentlyContinue
    if ($command) {
        return $command.Source
    }

    $arch = 'x64'
    $processArch = $env:PROCESSOR_ARCHITEW6432
    if (-not $processArch) {
        $processArch = $env:PROCESSOR_ARCHITECTURE
    }
    switch ($processArch) {
        'ARM64' { $arch = 'arm64' }
        'x86' { $arch = 'x86' }
    }

    $root = ${env:ProgramFiles(x86)}
    if (-not $root) {
        $root = 'C:\Program Files (x86)'
    }
    $bin = Join-Path $root 'Windows Kits\10\bin'

    if (Test-Path -LiteralPath $bin -PathType Container) {
        $versions = Get-ChildItem -LiteralPath $bin -Directory -ErrorAction SilentlyContinue |
            Where-Object { $_.Name -match '^10\.\d+' } |
            Sort-Object {
                try { [version]$_.Name } catch { [version]'0.0' }
            } -Descending
        foreach ($version in $versions) {
            $candidate = Join-Path (Join-Path $version.FullName $arch) 'makeappx.exe'
            if (Test-Path -LiteralPath $candidate -PathType Leaf) {
                return $candidate
            }
        }
        $candidate = Join-Path (Join-Path $bin $arch) 'makeappx.exe'
        if (Test-Path -LiteralPath $candidate -PathType Leaf) {
            return $candidate
        }
    }

    throw "MakeAppx.exe was not found in PATH or the Windows SDK ($bin). Install the Windows SDK to add files to an MSIX package."
}

$packagePath = [System.IO.Path]::GetFullPath($Package)
$outputPath = [System.IO.Path]::GetFullPath($Output)
$filePath = [System.IO.Path]::GetFullPath($File)

if (-not (Test-Path -LiteralPath $packagePath -PathType Leaf)) {
    throw "Input package not found: $packagePath"
}
if (-not (Test-Path -LiteralPath $filePath -PathType Leaf)) {
    throw "File to add not found: $filePath"
}
if ($packagePath -ieq $outputPath) {
    throw "Output package must differ from the input package: $outputPath"
}

$fileName = if ($Name) { $Name } else { [System.IO.Path]::GetFileName($filePath) }
if ([string]::IsNullOrWhiteSpace($fileName) -or (Split-Path -Leaf $fileName) -ne $fileName) {
    throw "Invalid package file name: $fileName"
}

$makeAppx = Find-MakeAppx
$tempRoot = Join-Path ([System.IO.Path]::GetTempPath()) ('lily-msix-' + [guid]::NewGuid().ToString('N'))
$stage = Join-Path $tempRoot 'stage'

try {
    New-Item -ItemType Directory -Path $tempRoot -Force | Out-Null

    $outputDir = Split-Path -Parent $outputPath
    if ($outputDir -and -not (Test-Path -LiteralPath $outputDir -PathType Container)) {
        New-Item -ItemType Directory -Path $outputDir -Force | Out-Null
    }
    if (Test-Path -LiteralPath $outputPath) {
        Remove-Item -LiteralPath $outputPath -Force
    }

    Write-Host "Unpacking MSIX: $packagePath"
    & $makeAppx unpack /p $packagePath /d $stage
    if ($LASTEXITCODE -ne 0) {
        throw "MakeAppx unpack failed with exit code $LASTEXITCODE"
    }

    # MakeAppx regenerates the block map; keeping the extracted one triggers a
    # spurious "Ignoring footprint file" warning (and a stale map would be wrong).
    $blockMap = Join-Path $stage 'AppxBlockMap.xml'
    if (Test-Path -LiteralPath $blockMap) {
        Remove-Item -LiteralPath $blockMap -Force
    }
    Copy-Item -LiteralPath $filePath -Destination (Join-Path $stage $fileName) -Force

    Write-Host "Packing MSIX with ${fileName}: $outputPath"
    & $makeAppx pack /o /d $stage /p $outputPath
    if ($LASTEXITCODE -ne 0) {
        throw "MakeAppx pack failed with exit code $LASTEXITCODE"
    }
}
finally {
    if (Test-Path -LiteralPath $tempRoot) {
        Remove-Item -LiteralPath $tempRoot -Recurse -Force -ErrorAction SilentlyContinue
    }
    if ($RemoveInput -and (Test-Path -LiteralPath $packagePath)) {
        Remove-Item -LiteralPath $packagePath -Force -ErrorAction SilentlyContinue
    }
}

Write-Host "MSIX package created: $outputPath"
