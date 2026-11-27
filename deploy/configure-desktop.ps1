param([Parameter(Mandatory=$true)][string]$RealCodex,[string]$Directory="$env:USERPROFILE\.qizhan-codex")
$ErrorActionPreference='Stop'
if(-not (Test-Path $RealCodex)){throw 'Actual Codex backend binary not found.'}
New-Item -ItemType Directory -Path $Directory -Force | Out-Null
$config=Join-Path $Directory 'desktop.json'
if(Test-Path $config){throw 'Existing configuration found; back it up before changing.'}
Add-Type -AssemblyName System.Security
$json=@{realCodex=(Resolve-Path $RealCodex).Path;endpointFile=(Join-Path $Directory 'desktop-endpoint.json')}|ConvertTo-Json -Compress
$encrypted=[Security.Cryptography.ProtectedData]::Protect([Text.Encoding]::UTF8.GetBytes($json),$null,[Security.Cryptography.DataProtectionScope]::CurrentUser)
[IO.File]::WriteAllBytes($config,$encrypted)
Write-Output 'Private configuration created. Desktop was not restarted.'
