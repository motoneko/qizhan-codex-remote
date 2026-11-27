param([Parameter(Mandatory=$true)][string]$AgentPath,[string]$ConfigPath="$env:USERPROFILE\.qizhan-codex\agent.json")
$ErrorActionPreference='Stop'
$resolved=(Resolve-Path $AgentPath).Path
if(-not (Test-Path $ConfigPath)){throw 'Pair this Windows user before installing automatic startup.'}
$action=New-ScheduledTaskAction -WorkingDirectory (Split-Path -Parent $resolved) -Execute $resolved -Argument ('run --config "'+$ConfigPath+'"')
$trigger=New-ScheduledTaskTrigger -AtLogOn -User ([Security.Principal.WindowsIdentity]::GetCurrent().Name)
$settings=New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1) -ExecutionTimeLimit ([TimeSpan]::Zero)
try {
Register-ScheduledTask -TaskName 'Qizhan Codex Agent' -Action $action -Trigger $trigger -Settings $settings -Description 'Connect this user Codex runtime to Qizhan' -Force | Out-Null
Start-ScheduledTask -TaskName 'Qizhan Codex Agent'

} catch {
 if(Get-ScheduledTask -TaskName 'Qizhan Codex Agent' -ErrorAction SilentlyContinue){throw}
 $shell=New-Object -ComObject WScript.Shell
 $link=$shell.CreateShortcut((Join-Path ([Environment]::GetFolderPath('Startup')) 'Qizhan Codex Windows Agent.lnk'))
 $link.TargetPath=$resolved
 $link.Arguments='run --config "'+$ConfigPath+'"'
 $link.WorkingDirectory=Split-Path -Parent $resolved
 $link.WindowStyle=7
 $link.Save()
 Start-Process -FilePath $resolved -ArgumentList ('run --config "'+$ConfigPath+'"') -WorkingDirectory (Split-Path -Parent $resolved) -WindowStyle Hidden
 Write-Output 'Per-user startup shortcut installed; desktop unchanged.'
}
