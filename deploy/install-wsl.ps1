param([Parameter(Mandatory=$true)][string]$Distribution,[Parameter(Mandatory=$true)][string]$LinuxUser,[Parameter(Mandatory=$true)][string]$AgentPath,[Parameter(Mandatory=$true)][string]$ConfigPath)
$ErrorActionPreference='Stop'
foreach($value in @($Distribution,$LinuxUser,$AgentPath,$ConfigPath)){if($value.Contains('"') -or $value.Contains("`n") -or $value.Contains("`r")){throw 'Invalid argument characters'}}
# A per-user Startup shortcut works on WSL installations without a systemd user bus.
# It starts the connector only; it never starts or restarts the Codex desktop app.
$startup=[Environment]::GetFolderPath('Startup')
$path=Join-Path $startup 'Qizhan Codex WSL Agent.lnk'
$shell=New-Object -ComObject WScript.Shell
$link=$shell.CreateShortcut($path)
$link.TargetPath=Join-Path $env:WINDIR 'System32\wsl.exe'
$link.Arguments='-d "'+$Distribution+'" -u "'+$LinuxUser+'" --exec "'+$AgentPath+'" run --config "'+$ConfigPath+'"'
$link.WindowStyle=7
$link.Description='Qizhan local Codex connector; no desktop restart'
$link.Save()
Write-Output 'Per-user WSL login shortcut installed. Existing Codex processes were not changed.'
