<#
.SYNOPSIS
Installs argus-agent as a Windows service, or updates it. Run it in an
administrator's PowerShell, with argus-agent-tray-windows-amd64.exe in the same folder.

.DESCRIPTION
Use this on a machine nobody signs in to. On your own PC, use the
installer instead: it is the same program, and both can't use the same port.

The program goes to Program Files, and the config and data to
ProgramData\argus-agent, which only administrators can open: the service runs as
SYSTEM, so nobody else may change what it runs or reads. A folder that is there
already is only used if it belongs to the administrators. An SSH key and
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

$admins = '*S-1-5-32-544' # by SID, since names depend on the language

# Everybody may create folders in ProgramData. The owner of one can always open it
# again, and may have put a config in it, so it has to come from an administrator.
function Assert-DataFolder {
    $items = @(Get-Item -LiteralPath $dataDir -Force)
    if (-not ($items[0].Attributes -band [IO.FileAttributes]::ReparsePoint)) { $items += @(Get-ChildItem -LiteralPath $dataDir -Recurse -Force) }
    foreach ($i in $items) {
        if ($i.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw "$($i.FullName) is a link to another place. Remove it, then run this again." }
        $owner = (Get-Acl -LiteralPath $i.FullName).GetOwner([Security.Principal.SecurityIdentifier]).Value
        if ($owner -notin 'S-1-5-18', 'S-1-5-32-544') {
            throw "$($i.FullName) belongs to $((Get-Acl -LiteralPath $i.FullName).Owner), not to the administrators, so somebody else may have prepared it. " +
                "Delete or rename $dataDir and run this again. If you are sure that it is yours, keep it with: icacls `"$dataDir`" /setowner $admins /T"
        }
    }
}

# Leaves the data folder to SYSTEM and the administrators, whatever was allowed before.
function Protect-DataFolder {
    $acl = New-Object Security.AccessControl.DirectorySecurity
    $acl.SetSecurityDescriptorSddlForm('O:BAG:BAD:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)')
    Set-Acl -LiteralPath $dataDir -AclObject $acl
    if (Get-ChildItem -LiteralPath $dataDir -Force) {
        icacls "$dataDir\*" /reset /T /Q | Out-Null
        if ($LASTEXITCODE -ne 0) { throw 'could not restrict the files in the data folder' }
    }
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

$kept = Test-Path -LiteralPath $dataDir
if ($kept) { Assert-DataFolder }
if ($installed) { Invoke-Agent '-remove-service' }
New-Item -ItemType Directory -Force $programDir | Out-Null
if (-not $kept) { New-Item -ItemType Directory $dataDir | Out-Null } # fails if somebody was quicker
Protect-DataFolder
if (-not $kept -and (Get-ChildItem -LiteralPath $dataDir -Force)) { throw "somebody else put files in $dataDir; delete it and run this again" }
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
