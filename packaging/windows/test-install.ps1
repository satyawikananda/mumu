# Clean install, upgrade, portable and missing-runtime checks for the Windows
# stage. Run on a Windows runner or a clean Windows VM:
#
#   powershell -NoProfile -ExecutionPolicy Bypass -File packaging/windows/test-install.ps1 `
#     -Stage build\windows-amd64
#
# Optional -PreviousInstaller tests an installer-over-installer upgrade. The
# previous build only proves the installer path and DB preservation; it is not a
# schema migration from a released Windows version.

param(
    [Parameter(Mandatory = $true)][string]$Stage,
    [string]$Version = "",
    [string]$PreviousInstaller = "",
    [string]$Evidence = ""
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

function Fail([string]$Message) {
    throw "test-install: $Message"
}

function Get-Sha256([string]$Path) {
    (Get-FileHash -Algorithm SHA256 -LiteralPath $Path).Hash.ToLowerInvariant()
}

function Invoke-App([string]$Exe, [string[]]$Arguments) {
    $process = Start-Process -FilePath $Exe -ArgumentList $Arguments -Wait -PassThru -NoNewWindow
    return $process.ExitCode
}

function Invoke-Installer([string]$Installer, [string]$Target) {
    # NSIS /D must be the last argument and must not be quoted, even when the
    # target path contains spaces. Start-Process passes this raw string.
    $arguments = "/S /D=$Target"
    $process = Start-Process -FilePath $Installer -ArgumentList $arguments -Wait -PassThru
    if ($process.ExitCode -ne 0) { Fail "installer exit $($process.ExitCode)" }
}

function Invoke-Uninstaller([string]$Uninstaller) {
    # The NSIS uninstaller is a GUI subsystem program, so PowerShell neither
    # waits for it nor sets $LASTEXITCODE. Start-Process -Wait still returns
    # the launcher's exit code; the uninstaller may hand off to a copy in
    # %TEMP%, so callers wait for the install folder to disappear afterwards.
    $process = Start-Process -FilePath $Uninstaller -ArgumentList "/S" -Wait -PassThru
    if ($process.ExitCode -ne 0) { Fail "uninstaller exit $($process.ExitCode)" }
}

function Wait-Path([string]$Path, [bool]$Exists, [int]$Seconds = 15) {
    $deadline = (Get-Date).AddSeconds($Seconds)
    do {
        if ((Test-Path -LiteralPath $Path) -eq $Exists) { return }
        Start-Sleep -Milliseconds 250
    } while ((Get-Date) -lt $deadline)
    Fail "timed out waiting for path state: $Path exists=$Exists"
}

function Read-Diagnostics([string]$Path) {
    if (-not (Test-Path -LiteralPath $Path)) { Fail "diagnostics missing: $Path" }
    # The app writes UTF-8 without a BOM. Windows PowerShell 5.1 would read it
    # as ANSI and turn non-ASCII paths into a different string.
    return Get-Content -LiteralPath $Path -Raw -Encoding UTF8 | ConvertFrom-Json
}

function Assert-Check($Report, [string]$Name, [string]$Status) {
    $check = @($Report.checks | Where-Object { $_.name -eq $Name })
    if ($check.Count -ne 1) { Fail "diagnostics has $($check.Count) checks named $Name" }
    if ($check[0].status -ne $Status) {
        Fail "check $Name status $($check[0].status), want ${Status}: $($check[0].detail)"
    }
}

$stage = (Resolve-Path -LiteralPath $Stage).Path
if (-not $Version) {
    $config = Get-Content -LiteralPath (Join-Path (Split-Path -Parent (Split-Path -Parent $PSScriptRoot)) "mygo.json") -Raw | ConvertFrom-Json
    $Version = $config.version
}
$installer = Get-ChildItem -LiteralPath $stage -Filter "*-setup-*.exe" | Select-Object -First 1
if (-not $installer) { Fail "no installer in $stage" }
$portable = Get-ChildItem -LiteralPath $stage -Filter "*-portable.zip" | Select-Object -First 1
if (-not $portable) { Fail "no portable archive in $stage" }

$root = Join-Path $env:TEMP ("mumu-qa-" + [guid]::NewGuid().ToString("N"))
# Windows PowerShell 5.1 reads a UTF-8 script without a BOM as ANSI, so a
# non-ASCII literal would silently become a different folder name. Build the
# suffix from code points to keep this file ASCII and the tested path Unicode.
$unicode = ([char]0x00FC).ToString() + "n" + ([char]0x00EF).ToString() + "code"
$installDir = Join-Path $root ("Programs with spaces\Mumu " + $unicode)
$portableDir = Join-Path $root ("Portable " + $unicode)
$startMenu = [Environment]::GetFolderPath("Programs")
$shortcut = Join-Path $startMenu "Mumu.lnk"
$uninstallKey = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\dev.satyawikananda.mumu"
$appData = Join-Path $env:APPDATA "Mumu"
$database = Join-Path $appData "mumu.db"
$evidencePath = if ($Evidence) { $Evidence } else { Join-Path $stage "install-evidence.json" }
$result = [ordered]@{
    version = $Version
    stage = $stage
    installer = $installer.FullName
    installer_sha256 = Get-Sha256 $installer.FullName
    portable = $portable.FullName
    portable_sha256 = Get-Sha256 $portable.FullName
    os = [System.Environment]::OSVersion.VersionString
    architecture = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
    checks = [ordered]@{}
}

try {
    New-Item -ItemType Directory -Path $root -Force | Out-Null

    if ($PreviousInstaller) {
        $previous = (Resolve-Path -LiteralPath $PreviousInstaller).Path
        Invoke-Installer $previous $installDir
        Wait-Path (Join-Path $installDir "Mumu.exe") $true
        $previousDiag = Join-Path $root "previous-diagnostics.json"
        $code = Invoke-App (Join-Path $installDir "Mumu.exe") @("--diagnostics", "--json", $previousDiag)
        if ($code -ne 0) { Fail "previous diagnostics exit $code" }
        Wait-Path $database $true
        $result.checks["upgrade_database_before"] = Get-Sha256 $database
    }

    Invoke-Installer $installer.FullName $installDir
    Wait-Path (Join-Path $installDir "Mumu.exe") $true
    Wait-Path $shortcut $true
    if (-not (Test-Path -LiteralPath $uninstallKey)) { Fail "uninstall registry entry missing" }
    $result.checks["install"] = "ok"

    $exe = Join-Path $installDir "Mumu.exe"
    $installedDiag = Join-Path $root "installed-diagnostics.json"
    $code = Invoke-App $exe @("--diagnostics", "--json", $installedDiag)
    if ($code -ne 0) { Fail "installed diagnostics exit $code" }
    $report = Read-Diagnostics $installedDiag
    if ($report.paths.portable -ne $false) { Fail "installed build reports portable mode" }
    Assert-Check $report "storage" "ok"
    Assert-Check $report "runtime" "ok"
    Assert-Check $report "runtime-manifest" "ok"
    $presentation = @($report.checks | Where-Object { $_.name -eq "presentation" })
    if ($presentation.Count -ne 1 -or $presentation[0].status -ne "ok" -or
        $presentation[0].detail -ne "software") {
        Fail "installed build does not report software presentation"
    }
    Wait-Path $database $true
    $databaseBefore = Get-Sha256 $database
    $result.checks["diagnostics_installed"] = "ok"

    # Reinstall the same version over the installed app.
    Invoke-Installer $installer.FullName $installDir
    Wait-Path (Join-Path $installDir "Mumu.exe") $true
    if ((Get-Sha256 $database) -ne $databaseBefore) { Fail "reinstall changed the database" }
    $code = Invoke-App $exe @("--diagnostics", "--json", (Join-Path $root "reinstall-diagnostics.json"))
    if ($code -ne 0) { Fail "reinstall diagnostics exit $code" }
    $result.checks["reinstall_database"] = "preserved"

    if ($PreviousInstaller) {
        if ((Get-Sha256 $database) -ne $result.checks["upgrade_database_before"]) {
            Fail "upgrade changed the database"
        }
        $result.checks["upgrade_database"] = "preserved"
    }

    # Missing libmpv must be reported, never a crash or audio-only success.
    $libmpv = Join-Path $installDir "libmpv"
    Rename-Item -LiteralPath $libmpv -NewName "libmpv.off"
    try {
        $missingRuntime = Join-Path $root "missing-runtime.json"
        $code = Invoke-App $exe @("--diagnostics", "--json", $missingRuntime)
        if ($code -ne 2 -and $code -ne 4) { Fail "missing runtime diagnostics exit $code, want 2 or 4" }
        $report = Read-Diagnostics $missingRuntime
        $result.checks["missing_runtime"] = "reported"
    } finally {
        Rename-Item -LiteralPath (Join-Path $installDir "libmpv.off") -NewName "libmpv"
    }

    $sqlite = Join-Path $installDir "Sqlitecore.dll"
    Rename-Item -LiteralPath $sqlite -NewName "Sqlitecore.dll.off"
    try {
        $missingSQLite = Join-Path $root "missing-sqlite.json"
        $code = Invoke-App $exe @("--diagnostics", "--json", $missingSQLite)
        if ($code -ne 2 -and $code -ne 3) { Fail "missing SQLite diagnostics exit $code, want 2 or 3" }
        $report = Read-Diagnostics $missingSQLite
        $result.checks["missing_sqlite"] = "reported"
    } finally {
        Rename-Item -LiteralPath (Join-Path $installDir "Sqlitecore.dll.off") -NewName "Sqlitecore.dll"
    }

    $uninstaller = Join-Path $installDir "Uninstall.exe"
    Invoke-Uninstaller $uninstaller
    Wait-Path $installDir $false
    Wait-Path $shortcut $false
    if (Test-Path -LiteralPath $uninstallKey) { Fail "uninstall registry entry still present" }
    if (-not (Test-Path -LiteralPath $database)) { Fail "uninstall removed the user database" }
    if ((Get-Sha256 $database) -ne $databaseBefore) { Fail "uninstall changed the user database" }
    $result.checks["uninstall"] = "data preserved"

    Expand-Archive -LiteralPath $portable.FullName -DestinationPath $portableDir -Force
    $portableRoot = Join-Path $portableDir "Mumu"
    $portableExe = Join-Path $portableRoot "Mumu.exe"
    if (-not (Test-Path -LiteralPath (Join-Path $portableRoot "portable"))) { Fail "portable marker missing" }
    $portableDiag = Join-Path $root "portable-diagnostics.json"
    $code = Invoke-App $portableExe @("--diagnostics", "--json", $portableDiag)
    if ($code -ne 0) { Fail "portable diagnostics exit $code" }
    $report = Read-Diagnostics $portableDiag
    if ($report.paths.portable -ne $true) { Fail "portable build does not report portable mode" }
    $portableData = Join-Path $portableRoot "data"
    Wait-Path (Join-Path $portableData "mumu.db") $true
    if (-not $report.paths.user_data.StartsWith($portableRoot, [StringComparison]::OrdinalIgnoreCase)) {
        Fail "portable data path is outside the portable folder: $($report.paths.user_data)"
    }
    if ((Get-Sha256 $database) -ne $databaseBefore) { Fail "portable run changed the installed database" }
    $result.checks["portable"] = "data beside exe"

    $result.checks["database_sha256"] = $databaseBefore
    $result.ok = $true
} catch {
    $result.ok = $false
    $result.error = $_.Exception.Message
    throw
} finally {
    if (Test-Path -LiteralPath (Join-Path $installDir "Uninstall.exe")) {
        try {
            Start-Process -FilePath (Join-Path $installDir "Uninstall.exe") -ArgumentList "/S" -Wait | Out-Null
        } catch {}
    }
    $result | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath $evidencePath -Encoding utf8
    Write-Host "evidence: $evidencePath"
    Remove-Item -LiteralPath $root -Recurse -Force -ErrorAction SilentlyContinue
}
