# Tests the downloaded install.ps1 against a local HTTP directory holding
# SHA256SUMS and the candidate installer. Run on Windows:
#
#   powershell -NoProfile -ExecutionPolicy Bypass -File packaging/windows/test-install-script.ps1 `
#     -Stage build\windows-amd64
#
# The script installs into the normal per-user folder, checks diagnostics,
# uninstalls, and leaves %APPDATA%\Mumu alone.

param(
    [Parameter(Mandatory = $true)][string]$Stage,
    [int]$Port = 18766,
    [string]$Evidence = ""
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

function Fail([string]$Message) {
    throw "test-install-script: $Message"
}

function Wait-Path([string]$Path, [bool]$Exists, [int]$Seconds = 15) {
    $deadline = (Get-Date).AddSeconds($Seconds)
    do {
        if ((Test-Path -LiteralPath $Path) -eq $Exists) { return }
        Start-Sleep -Milliseconds 250
    } while ((Get-Date) -lt $deadline)
    Fail "timed out waiting for path state: $Path exists=$Exists"
}

function Invoke-Uninstaller([string]$Uninstaller) {
    # The NSIS uninstaller is a GUI subsystem program, so PowerShell neither
    # waits for it nor sets $LASTEXITCODE. Start-Process -Wait still returns
    # the launcher's exit code; the uninstaller may hand off to a copy in
    # %TEMP%, so callers wait for the install folder to disappear afterwards.
    $process = Start-Process -FilePath $Uninstaller -ArgumentList "/S" -Wait -PassThru
    if ($process.ExitCode -ne 0) { Fail "uninstaller exit $($process.ExitCode)" }
}

$stage = (Resolve-Path -LiteralPath $Stage).Path
$installScript = Join-Path $stage "install.ps1"
if (-not (Test-Path -LiteralPath $installScript)) { Fail "missing $installScript" }

$installDir = Join-Path $env:LOCALAPPDATA "Programs\Mumu"
$exe = Join-Path $installDir "Mumu.exe"
$uninstaller = Join-Path $installDir "Uninstall.exe"
$database = Join-Path (Join-Path $env:APPDATA "Mumu") "mumu.db"
$evidencePath = if ($Evidence) { $Evidence } else { Join-Path $stage "install-script-evidence.json" }
$result = [ordered]@{
    stage = $stage
    install_script = $installScript
    os = [System.Environment]::OSVersion.VersionString
    checks = [ordered]@{}
}

$server = Start-Job -ScriptBlock {
    param($Directory, $ListenPort)
    $listener = [System.Net.HttpListener]::new()
    $listener.Prefixes.Add("http://127.0.0.1:$ListenPort/")
    $listener.Start()
    try {
        while ($listener.IsListening) {
            $context = $listener.GetContext()
            try {
                $relative = [Uri]::UnescapeDataString($context.Request.Url.AbsolutePath.TrimStart('/'))
                $path = Join-Path $Directory $relative
                if (Test-Path -LiteralPath $path) {
                    $bytes = [IO.File]::ReadAllBytes($path)
                    $context.Response.ContentLength64 = $bytes.Length
                    $context.Response.OutputStream.Write($bytes, 0, $bytes.Length)
                } else {
                    $context.Response.StatusCode = 404
                }
            } finally {
                $context.Response.Close()
            }
        }
    } finally {
        $listener.Stop()
        $listener.Close()
    }
} -ArgumentList $stage, $Port

try {
    Start-Sleep -Seconds 1
    $env:MUMU_INSTALL_URL = "http://127.0.0.1:$Port/"
    $env:MUMU_NO_OPEN = "1"

    & powershell -NoProfile -ExecutionPolicy Bypass -File $installScript
    if ($LASTEXITCODE -ne 0) { Fail "install.ps1 exit $LASTEXITCODE" }
    Wait-Path $exe $true
    $result.checks["install"] = "ok"

    $diag = Join-Path $env:TEMP ("mumu-install-script-" + [guid]::NewGuid().ToString("N") + ".json")
    $process = Start-Process -FilePath $exe -ArgumentList @("--diagnostics", "--json", $diag) -Wait -PassThru -NoNewWindow
    if ($process.ExitCode -ne 0) { Fail "installed diagnostics exit $($process.ExitCode)" }
    $report = Get-Content -LiteralPath $diag -Raw -Encoding UTF8 | ConvertFrom-Json
    if ($report.paths.portable -ne $false) { Fail "install.ps1 installed a portable build" }
    $result.checks["diagnostics"] = "ok"
    Remove-Item -LiteralPath $diag -Force -ErrorAction SilentlyContinue

    if (Test-Path -LiteralPath $database) {
        $result.checks["database"] = "present"
    }

    Invoke-Uninstaller $uninstaller
    Wait-Path $installDir $false
    $result.checks["uninstall"] = "ok"
    $result.ok = $true
} catch {
    $result.ok = $false
    $result.error = $_.Exception.Message
    throw
} finally {
    Remove-Item Env:MUMU_INSTALL_URL -ErrorAction SilentlyContinue
    Remove-Item Env:MUMU_NO_OPEN -ErrorAction SilentlyContinue
    Stop-Job $server -ErrorAction SilentlyContinue
    Remove-Job $server -Force -ErrorAction SilentlyContinue
    if (Test-Path -LiteralPath $uninstaller) {
        try { Start-Process -FilePath $uninstaller -ArgumentList "/S" -Wait | Out-Null } catch {}
    }
    $result | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath $evidencePath -Encoding utf8
    Write-Host "evidence: $evidencePath"
}
