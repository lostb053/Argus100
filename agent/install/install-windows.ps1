<#
.SYNOPSIS
Installs argus-agent as a Windows service, or updates it. Run it in an
administrator's PowerShell, with argus-agent-tray-windows-amd64.exe in the same folder.

.DESCRIPTION
Use this on a machine nobody signs in to. On your own PC, use the
installer instead: it is the same program, and both can't use the same port.

The program goes to Program Files, and the config and data to
ProgramData\argus-agent, which only administrators can open: the service runs as
SYSTEM, so nobody else may change what it runs or reads. An SSH key and
known_hosts file named in the config have to be readable by SYSTEM.

.EXAMPLE
.\install-windows.ps1 -Listen 192.168.1.20:7780
.\install-windows.ps1 -Remove
#>
#Requires -RunAsAdministrator
param(
    [string[]]$Listen = @(),
    [switch]$Remove
)
$ErrorActionPreference = 'Stop'
$programDir = Join-Path $env:ProgramFiles 'argus-agent'
$dataDir = Join-Path $env:ProgramData 'argus-agent'
$exe = Join-Path $programDir 'argus-agent.exe'
$config = Join-Path $dataDir 'config.yaml'

function Invoke-Agent([string]$Option) {
    & $exe $Option -config $config | Out-Default # piped, or PowerShell would not wait for it
    if ($LASTEXITCODE -ne 0) { throw "argus-agent $Option failed" }
}

$installed = Get-Service argus-agent -ErrorAction SilentlyContinue
if ($Remove) {
    if ($installed) { Invoke-Agent '-remove-service' }
    if (Test-Path $programDir) { Remove-Item $programDir -Recurse -Force }
    "Removed. The config and data in $dataDir are still there."
    return
}

foreach ($a in $Listen) {
    if ($a -notmatch '^[A-Za-z0-9.:\[\]-]+:\d+$') { throw "-Listen needs ADDRESS:PORT, not '$a'" }
}
$source = Join-Path $PSScriptRoot 'argus-agent-tray-windows-amd64.exe'
if (-not (Test-Path $source)) { throw "$source is missing; download it from the release first" }

if ($installed) { Invoke-Agent '-remove-service' }
New-Item -ItemType Directory -Force $programDir, $dataDir | Out-Null
# SYSTEM and Administrators by SID, since their names depend on the language.
icacls $dataDir /inheritance:r /grant:r '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' | Out-Null
if ($LASTEXITCODE -ne 0) { throw 'could not restrict the data folder' }
Copy-Item $source $exe -Force

if (-not (Test-Path $config)) {
    $bytes = [byte[]]::new(32)
    $random = [Security.Cryptography.RandomNumberGenerator]::Create()
    $random.GetBytes($bytes)
    $random.Dispose()
    $token = -join ($bytes | ForEach-Object { $_.ToString('x2') })
    $lines = @('listen:', '  - "127.0.0.1:7780"')
    $lines += $Listen | ForEach-Object { "  - `"$_`"" }
    $lines += "token: `"$token`"", 'hosts:', "  - name: $($env:COMPUTERNAME.ToLower())", '    mode: local'
    [IO.File]::WriteAllLines($config, [string[]]$lines)
    "Wrote $config with a new token."
} elseif ($Listen) {
    "Kept ${config}: change listen there."
}
Invoke-Agent '-install-service'
"Running. The token is in $config, the log in argus-agent.log beside it."
"Let the devices that need it in, for example:"
"  New-NetFirewallRule -DisplayName 'Argus Agent' -Direction Inbound -Protocol TCP -LocalPort 7780 -RemoteAddress LocalSubnet -Action Allow"
