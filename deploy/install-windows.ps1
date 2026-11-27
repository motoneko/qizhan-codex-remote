param([Parameter(Mandatory=$true)][string]$AgentPath,[string]$ConfigPath="$env:USERPROFILE\.qizhan-codex\agent.json")
$ErrorActionPreference='Stop'
$resolved=(Resolve-Path $AgentPath).Path
if(-not (Test-Path $ConfigPath)){throw 'Pair this Windows user before installing automatic startup.'}
$action=New-ScheduledTaskAction -Execute $resolved -Argument ('run --config "'+$ConfigPath+'"')
$trigger=New-ScheduledTaskTrigger -AtLogOn -User ([Security.Principal.WindowsIdentity]::GetCurrent().Name)
$settings=New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1) -ExecutionTimeLimit ([TimeSpan]::Zero)
Register-ScheduledTask -TaskName 'Qizhan Codex Agent' -Action $action -Trigger $trigger -Settings $settings -Description 'Connect this user Codex runtime to Qizhan' -Force | Out-Null
Start-ScheduledTask -TaskName 'Qizhan Codex Agent'
