$ErrorActionPreference='Stop'
$dir=Join-Path ([IO.Path]::GetTempPath()) ('qizhan-installer-test-'+[guid]::NewGuid())
try {
 Expand-Archive -LiteralPath 'bin/installers/windows-amd64.zip' -DestinationPath $dir
 $manifest=@{version=1;relay='https://portal.test';code=('a'*64);name='test';platform='windows-amd64';expires=[DateTimeOffset]::UtcNow.AddMinutes(5).ToUnixTimeSeconds()}|ConvertTo-Json
 [IO.File]::WriteAllText((Join-Path $dir 'pairing.json'),$manifest,[Text.Encoding]::UTF8)
 foreach($script in Get-ChildItem $dir -Filter '*.ps1'){
  $tokens=$null;$parseErrors=$null
  [Management.Automation.Language.Parser]::ParseFile($script.FullName,[ref]$tokens,[ref]$parseErrors)|Out-Null
  if($parseErrors){throw "Installer script parse failed: $($script.Name)"}
 }
 & powershell.exe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $dir 'install.ps1') -CheckOnly
 if($LASTEXITCODE -ne 0){throw 'Valid installer package rejected'}
 Add-Content -LiteralPath (Join-Path $dir 'qizhan-agent.exe') -Value 'tamper'
 $failed=Start-Process powershell.exe -ArgumentList ('-NoProfile -ExecutionPolicy Bypass -File "'+(Join-Path $dir 'install.ps1')+'" -CheckOnly') -Wait -PassThru -WindowStyle Hidden -RedirectStandardError (Join-Path $dir 'expected-error.log') -RedirectStandardOutput (Join-Path $dir 'expected-output.log')
 if($failed.ExitCode -eq 0){throw 'Tampered installer accepted'}
 Write-Output 'PASS native Windows installer syntax, integrity and tamper rejection; no installation or desktop restart.'
} finally {Remove-Item -LiteralPath $dir -Recurse -Force -ErrorAction SilentlyContinue}
