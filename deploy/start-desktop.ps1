param([Parameter(Mandatory=$true)][string]$BridgePath)
$ErrorActionPreference='Stop'
# This launcher NEVER kills/restarts a running desktop application.
$package=Get-AppxPackage OpenAI.Codex | Select-Object -First 1
if(-not $package){throw 'Codex desktop application not found.'}
$appRoot=Join-Path $package.InstallLocation 'app'
$desktop=Join-Path $appRoot 'Codex.exe'
if(-not (Test-Path $desktop)){throw 'Desktop executable layout changed; inspect before proceeding.'}
$running=Get-Process -ErrorAction SilentlyContinue | Where-Object {$_.Path -eq $desktop -or $_.Path -eq (Join-Path $appRoot "ChatGPT.exe")}
if($running){throw 'Close Codex yourself after all work finishes. This launcher will not interrupt it.'}
$env:CODEX_CLI_PATH=(Resolve-Path $BridgePath).Path
Start-Process -FilePath $desktop
