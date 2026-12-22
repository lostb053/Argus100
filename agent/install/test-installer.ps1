<#
.SYNOPSIS
Tests argus-agent-setup.exe on a computer without the agent, as CI does:
installs it, opens the window, installs it again and removes it.
#>
param([Parameter(Mandatory)][string]$Picture)
$ErrorActionPreference = 'Stop'
$dir = "$env:LOCALAPPDATA\Programs\Argus Agent"
$exe = "$dir\Argus Agent.exe"
if (Test-Path $dir) { throw "$dir exists already" }

Add-Type -AssemblyName System.Drawing
Add-Type @'
using System;
using System.Runtime.InteropServices;
public static class Win {
    [StructLayout(LayoutKind.Sequential)] public struct Rect { public int Left, Top, Right, Bottom; }
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr window, out Rect rect);
    [DllImport("user32.dll")] public static extern bool PrintWindow(IntPtr window, IntPtr dc, uint flags);
}
'@

function Install-Agent {
    $p = Start-Process ./argus-agent-setup.exe '/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART' -PassThru -Wait
    if ($p.ExitCode) { throw "the installer ended with $($p.ExitCode)" }
}

function Wait-For([string]$What, [scriptblock]$Test) {
    foreach ($i in 1..60) {
        $found = & $Test
        if ($found) { return $found }
        Start-Sleep -Milliseconds 500
    }
    Get-Content "$dir\*.log" -ErrorAction SilentlyContinue
    throw "waited 30 seconds for $What"
}

function Get-AgentStatus {
    if (-not (Test-Path "$dir\config.yaml")) { return }
    $token = (Select-String "$dir\config.yaml" -Pattern '^token: "(.*)"').Matches[0].Groups[1].Value
    try { Invoke-RestMethod http://127.0.0.1:7780/v1/status -Headers @{ Authorization = "Bearer $token" } } catch { $null }
}

function Get-AgentWindow { Get-Process ArgusAgent -ErrorAction SilentlyContinue | Where-Object { $_.Path -like "$dir\window\*" } }

Install-Agent
$run = Get-ItemPropertyValue 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' 'Argus Agent'
"at sign-in: $run"

# The first start makes a config and opens the window.
Start-Process $exe
$status = Wait-For 'the agent' { Get-AgentStatus }
"agent $($status.agent.version) watches $($status.hosts.name -join ', ')"
$window = Wait-For 'the window' { Get-AgentWindow | Where-Object MainWindowHandle }
Start-Sleep 8
$window.Refresh()
if ($window.HasExited) {
    Get-WinEvent -FilterHashtable @{ LogName = 'Application'; ProviderName = '.NET Runtime' } -MaxEvents 1 -ErrorAction SilentlyContinue | ForEach-Object Message
    throw 'the window crashed'
}
$start = $window.TotalProcessorTime.TotalSeconds
$rect = New-Object Win+Rect
[void][Win]::GetWindowRect($window.MainWindowHandle, [ref]$rect)
$image = New-Object Drawing.Bitmap ($rect.Right - $rect.Left), ($rect.Bottom - $rect.Top)
$graphics = [Drawing.Graphics]::FromImage($image)
$dc = $graphics.GetHdc()
[void][Win]::PrintWindow($window.MainWindowHandle, $dc, 2)
$graphics.ReleaseHdc($dc)
$image.Save($Picture)
$before = $window.TotalProcessorTime.TotalMilliseconds
Start-Sleep 20
$window.Refresh()
$rest = ($window.TotalProcessorTime.TotalMilliseconds - $before) / 200
"the window took $start s of processor time to start, then $rest% of a core, and $([math]::Round($window.PrivateMemorySize64 / 1MB)) MB"
if ($rest -gt 10) { throw 'the window is busy although nothing happens' }

# The limit for a program that is always on: 1.3% of one core, and 150 MB.
$agent = Get-Process 'Argus Agent' | Where-Object Path -eq $exe
$before = $agent.TotalProcessorTime.TotalMilliseconds
Start-Sleep 60
$agent.Refresh()
$rest = ($agent.TotalProcessorTime.TotalMilliseconds - $before) / 600
$memory = [math]::Round($agent.WorkingSet64 / 1MB)
"the agent uses $rest% of a core, and $memory MB"
if ($rest -gt 1.3 -or $memory -gt 150) { throw 'the agent uses too much' }

# A second start shows the same window, and closing it leaves the agent running.
Start-Process $exe -Wait
if (@(Get-AgentWindow).Count -ne 1) { throw 'there is more than one window' }
[void]$window.CloseMainWindow()
if (-not $window.WaitForExit(10000)) { throw 'the window does not close' }
if (-not (Get-AgentStatus)) { throw 'the agent stopped with its window' }

$config = Get-FileHash "$dir\config.yaml"
Install-Agent # an update stops the agent and keeps the config
if ((Get-FileHash "$dir\config.yaml").Hash -ne $config.Hash) { throw 'the update changed the config' }
Start-Process $exe '-background'
[void](Wait-For 'the updated agent' { Get-AgentStatus })
if (Get-AgentWindow) { throw '-background opened the window' }

Start-Process "$dir\unins000.exe" '/VERYSILENT', '/SUPPRESSMSGBOXES' -Wait
[void](Wait-For 'the uninstaller' { -not (Test-Path $exe) })
if (Get-Process 'Argus Agent', ArgusAgent -ErrorAction SilentlyContinue) { throw 'the agent still runs' }
if ((Get-Item 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run').GetValue('Argus Agent')) { throw 'it still starts at sign-in' }
"left: $((Get-ChildItem $dir).Name -join ', ')"
if (-not (Test-Path "$dir\config.yaml")) { throw 'the config is gone' }
