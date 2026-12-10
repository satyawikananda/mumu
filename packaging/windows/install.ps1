# Installs Mumu for the current user from the latest Windows x64 release.
#
#   irm https://github.com/satyawikananda/mumu/releases/latest/download/install.ps1 | iex
#
# The installer and its SHA-256 are fetched from the same release. The app is
# installed per user in %LOCALAPPDATA%\Programs\Mumu, or in the folder of an
# earlier install, and is not started when MUMU_NO_OPEN=1.
#
# This asset is a candidate. It only works after a Windows release is published
# with SHA256SUMS and mumu-setup-<version>-amd64.exe.

& {
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$appName = 'Mumu'
$repo = 'satyawikananda/mumu'
$uninstallKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\dev.satyawikananda.mumu'

# Tests point this at a local HTTP directory holding SHA256SUMS and the
# installer. A release uses the latest stable release.
$base = $env:MUMU_INSTALL_URL
if (-not $base) {
    $base = "https://github.com/$repo/releases/latest/download/"
}
$base = $base.TrimEnd('/') + '/'
$noOpen = $env:MUMU_NO_OPEN -eq '1'

function Get-Arch {
    $arch = $env:PROCESSOR_ARCHITEW6432
    if (-not $arch) { $arch = $env:PROCESSOR_ARCHITECTURE }
    if ($arch -eq 'AMD64') {
        try {
            if ((Get-CimInstance Win32_Processor -ErrorAction Stop |
                    Select-Object -First 1).Architecture -eq 12) {
                $arch = 'ARM64'
            }
        } catch {}
    }
    if ($arch -ne 'AMD64') {
        throw "$appName is made for Windows x64; this PC is $arch"
    }
    return 'amd64'
}

function Get-File([string]$Url, [string]$Path) {
    Invoke-WebRequest -UseBasicParsing -Uri $Url -OutFile $Path
}

function Install-App {
    try {
        [Net.ServicePointManager]::SecurityProtocol =
            [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    } catch {}

    $arch = Get-Arch
    $work = Join-Path ([IO.Path]::GetTempPath()) ([IO.Path]::GetRandomFileName())
    New-Item -ItemType Directory -Path $work | Out-Null
    try {
        $sumsFile = Join-Path $work 'SHA256SUMS'
        Get-File ($base + 'SHA256SUMS') $sumsFile

        $pattern = '^([0-9a-fA-F]{64}) [ *](mumu-setup-[^ ]+-' + $arch + '\.exe)$'
        $line = Get-Content -LiteralPath $sumsFile |
            Where-Object { $_ -match $pattern } |
            Select-Object -Last 1
        if (-not $line) {
            throw "the release has no Windows $arch installer in SHA256SUMS"
        }
        $null = $line -match $pattern
        $expected = $Matches[1].ToLowerInvariant()
        $name = $Matches[2]

        $setup = Join-Path $work $name
        Get-File ($base + $name) $setup
        $actual = (Get-FileHash -Algorithm SHA256 -LiteralPath $setup).Hash.ToLowerInvariant()
        if ($actual -ne $expected) {
            throw "SHA-256 mismatch for $name"
        }

        $process = Start-Process -FilePath $setup -ArgumentList @('/S') -Wait -PassThru
        if ($process.ExitCode -ne 0) {
            throw "installer exited $($process.ExitCode)"
        }

        $installDir = (Get-ItemProperty -Path $uninstallKey -ErrorAction SilentlyContinue).InstallLocation
        if (-not $installDir) {
            $installDir = Join-Path $env:LOCALAPPDATA 'Programs\Mumu'
        }
        $exe = Join-Path $installDir 'Mumu.exe'
        if (-not $noOpen -and (Test-Path -LiteralPath $exe)) {
            Start-Process -FilePath $exe
        }
    } finally {
        Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue
    }
}

Install-App
}
