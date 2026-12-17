[CmdletBinding()]
param(
    [string]$AgentPath = 'C:\Program Files\DeskPeer\DeskPeer.exe',
    [string]$ConfigPath = "$env:APPDATA\DeskPeer\agent.json",
    [string]$ServicePath = 'C:\Program Files\DeskPeer\deskpeer-service.exe',
    [switch]$CheckOnly,
    [switch]$Uninstall
)

$ErrorActionPreference = 'Stop'
$ServiceName = 'DeskPeerService'

function Assert-File {
    param([string]$Path, [string]$Label)
    if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) {
        throw "$Label not found: $Path"
    }
}

function Test-Administrator {
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    $principal = New-Object Security.Principal.WindowsPrincipal($identity)
    return $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

function Invoke-Checked {
    param([string]$File, [string[]]$Arguments)
    & $File @Arguments
    if ($LASTEXITCODE -ne 0) {
        throw "Command failed with exit code $LASTEXITCODE`: $File $($Arguments -join ' ')"
    }
}

function Get-AgentProcesses {
    $matched = @()
    $procs = Get-CimInstance Win32_Process -Filter "Name='DeskPeer.exe' OR Name='deskpeer-agent.exe'" -ErrorAction SilentlyContinue
    foreach ($p in $procs) {
        if ($p.Name -ieq 'deskpeer-agent.exe' -or ($p.CommandLine -match '(^|\s)--agent(\s|$)')) {
            $gp = Get-Process -Id $p.ProcessId -ErrorAction SilentlyContinue
            if ($null -ne $gp) {
                $matched += $gp
            }
        }
    }
    return @($matched)
}

function Get-AgentLogPath {
    $base = Split-Path -Parent $ConfigPath
    try {
        $config = Get-Content -LiteralPath $ConfigPath -Raw | ConvertFrom-Json
        if ($config.log_file) {
            if ([IO.Path]::IsPathRooted([string]$config.log_file)) {
                return [string]$config.log_file
            }
            return Join-Path $base ([string]$config.log_file)
        }
    } catch {
    }
    return Join-Path $base 'agent.log'
}

function Show-Log {
    param([string]$Path, [int]$Tail = 30)
    if (Test-Path -LiteralPath $Path -PathType Leaf) {
        Write-Host "--- $Path ---"
        Get-Content -LiteralPath $Path -Tail $Tail
    }
}

function Wait-ForAgentCount {
    param([int]$Expected, [int]$TimeoutSeconds = 20)
    $deadline = (Get-Date).AddSeconds($TimeoutSeconds)
    do {
        $agents = Get-AgentProcesses
        if ($agents.Count -eq $Expected) {
            return $agents
        }
        Start-Sleep -Milliseconds 500
    } while ((Get-Date) -lt $deadline)
    $agents = Get-AgentProcesses
    throw "Expected $Expected Agent process(es), found $($agents.Count)."
}

function Wait-ForServiceState {
    param([string]$Expected, [int]$TimeoutSeconds = 20)
    $deadline = (Get-Date).AddSeconds($TimeoutSeconds)
    do {
        $service = Get-Service -Name $ServiceName -ErrorAction SilentlyContinue
        if ($null -eq $service -and $Expected -eq 'Missing') {
            return
        }
        if ($null -ne $service -and $service.Status.ToString() -eq $Expected) {
            return
        }
        Start-Sleep -Milliseconds 500
    } while ((Get-Date) -lt $deadline)
    throw "Service $ServiceName did not reach state $Expected."
}

Assert-File -Path $AgentPath -Label 'Agent'
Assert-File -Path $ConfigPath -Label 'Config'
Assert-File -Path $ServicePath -Label 'Service'

Write-Host 'Running service preflight...'
Invoke-Checked -File $ServicePath -Arguments @('check', '--agent', $AgentPath, '--config', $ConfigPath)
Show-Log -Path (Get-AgentLogPath) -Tail 20
if ($CheckOnly) {
    Write-Host 'CheckOnly complete.'
    return
}
if (-not (Test-Administrator)) {
    throw 'Run without -CheckOnly from an administrator PowerShell.'
}

Write-Host 'Removing existing service and HKCU autostart to avoid duplicate Agents...'
$existingService = Get-Service -Name $ServiceName -ErrorAction SilentlyContinue
if ($null -ne $existingService) {
    try { & $ServicePath uninstall 2>$null | Out-Null } catch { }
}
$runKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
$runValue = Get-ItemProperty -Path $runKey -Name 'DeskPeer Agent' -ErrorAction SilentlyContinue
if ($null -ne $runValue) {
    try {
        if ([IO.Path]::GetFileName($AgentPath) -ieq 'DeskPeer.exe') {
            & $AgentPath --agent autostart uninstall 2>$null | Out-Null
        } else {
            & $AgentPath autostart uninstall 2>$null | Out-Null
        }
    } catch { }
}
$existing = Get-AgentProcesses
if ($existing.Count -gt 0) {
    $existing | Stop-Process -Force
    Start-Sleep -Seconds 1
}

Write-Host 'Installing service...'
Invoke-Checked -File $ServicePath -Arguments @('install', '--agent', $AgentPath, '--config', $ConfigPath)
Start-Sleep -Seconds 8
Invoke-Checked -File $ServicePath -Arguments @('status')
Get-Service -Name $ServiceName | Format-Table Status, Name, DisplayName -AutoSize

$currentSession = (Get-Process -Id $PID).SessionId
$agents = Wait-ForAgentCount -Expected 1 -TimeoutSeconds 20
$firstPid = $agents[0].Id
Write-Host "Agent PID=$firstPid SessionId=$($agents[0].SessionId) currentSession=$currentSession"
if ($agents[0].SessionId -ne $currentSession) {
    throw 'Agent is not running in the current user session.'
}

Write-Host 'Testing automatic Agent restart...'
Stop-Process -Id $firstPid -Force
Wait-ForAgentCount -Expected 0 -TimeoutSeconds 8 | Out-Null
$agents = Wait-ForAgentCount -Expected 1 -TimeoutSeconds 20
if ($agents[0].Id -eq $firstPid) {
    throw 'Agent PID did not change after restart.'
}
Write-Host "Restart OK: PID=$($agents[0].Id) SessionId=$($agents[0].SessionId)"

Write-Host 'Testing service stop/start...'
Stop-Service -Name $ServiceName -Force
Wait-ForServiceState -Expected 'Stopped' -TimeoutSeconds 20
Wait-ForAgentCount -Expected 0 -TimeoutSeconds 8 | Out-Null
Start-Service -Name $ServiceName
Wait-ForServiceState -Expected 'Running' -TimeoutSeconds 20
$agents = Wait-ForAgentCount -Expected 1 -TimeoutSeconds 20
Write-Host "Service cycle OK: PID=$($agents[0].Id) SessionId=$($agents[0].SessionId)"

Show-Log -Path (Join-Path $env:ProgramData 'DeskPeer\service.log') -Tail 30
Show-Log -Path (Get-AgentLogPath) -Tail 30

if ($Uninstall) {
    Write-Host 'Uninstalling service...'
    Invoke-Checked -File $ServicePath -Arguments @('uninstall')
    Wait-ForServiceState -Expected 'Missing' -TimeoutSeconds 20
    Wait-ForAgentCount -Expected 0 -TimeoutSeconds 8 | Out-Null
    Write-Host 'Service removed.'
}
Write-Host 'Verification complete.'
