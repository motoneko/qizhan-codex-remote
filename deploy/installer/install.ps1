param([switch]$CheckOnly)
$ErrorActionPreference='Stop'
function Check-Package {
 foreach($line in Get-Content -LiteralPath (Join-Path $PSScriptRoot 'SHA256SUMS')) {
  if($line -notmatch '^([0-9a-f]{64})  ([^/\\]+)$'){throw '安装包校验清单无效，请重新下载。'}
  $expected=$Matches[1];$name=$Matches[2]
  if((Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $PSScriptRoot $name)).Hash.ToLowerInvariant() -ne $expected){throw '安装包文件校验失败，请重新下载。'}
 }
 $manifest=Get-Content -Raw -Encoding UTF8 -LiteralPath (Join-Path $PSScriptRoot 'pairing.json')|ConvertFrom-Json
 if($manifest.version -ne 1 -or $manifest.platform -ne 'windows-amd64'){throw '请下载 Windows x64 安装包。'}
 if([DateTimeOffset]::UtcNow.ToUnixTimeSeconds() -ge $manifest.expires){throw '安装包已过期，请回网页重新下载。'}
}
try {
 Check-Package
 if($CheckOnly){Write-Output 'PASS package integrity and pairing metadata; no installation performed.';exit 0}
 Add-Type -AssemblyName System.Windows.Forms
 $dir=Join-Path $env:USERPROFILE '.qizhan-codex';$config=Join-Path $dir 'agent.json'
 if(Test-Path -LiteralPath $config){throw '本机已经绑定，原配置没有改动。请回网页查看设备；需要解绑时先在网页撤销。'}
 $package=Get-AppxPackage OpenAI.Codex | Select-Object -First 1
 if(-not $package){throw '请先在这台电脑安装并登录 Codex 桌面应用，再回网页下载新的安装包。'}
 $realCodex=Join-Path $package.InstallLocation 'app\resources\codex.exe'
 if(-not(Test-Path -LiteralPath $realCodex)){throw 'Codex 桌面版本的文件布局暂不支持，请保留原应用并联系站点维护者。'}
 $folder=New-Object System.Windows.Forms.FolderBrowserDialog
 $folder.Description='选择允许栖站查看和操作的项目目录（仅共享此目录及子目录）'
 $folder.ShowNewFolderButton=$false
 if($folder.ShowDialog() -ne [System.Windows.Forms.DialogResult]::OK){exit 0}
 $project=$folder.SelectedPath
 if($project.Contains(';') -or $project.Contains('"')){throw '项目路径包含不支持的字符。'}
 $answer=[System.Windows.Forms.MessageBox]::Show("将共享目录：`n$project`n`n连接程序会在本用户登录后自动启动。不会重启 Codex，也不会修改其模型配置。`n是否继续安装？",'栖站 · 连接这台电脑','YesNo','Question')
 if($answer -ne [System.Windows.Forms.DialogResult]::Yes){exit 0}
 New-Item -ItemType Directory -Path $dir -Force | Out-Null
 foreach($name in @('qizhan-agent.exe','qizhan-desktop-bridge.exe','start-desktop.ps1','configure-desktop.ps1','install-windows.ps1','LICENSE','THIRD_PARTY_NOTICES','THIRD_PARTY_GO_LICENSES.txt')){Copy-Item -LiteralPath (Join-Path $PSScriptRoot $name) -Destination (Join-Path $dir $name) -Force}
 if(-not(Test-Path (Join-Path $dir 'desktop.json'))){& (Join-Path $dir 'configure-desktop.ps1') -RealCodex $realCodex -Directory $dir}
 $agent=Join-Path $dir 'qizhan-agent.exe'
 & $agent pair --bundle (Join-Path $PSScriptRoot 'pairing.json') --config $config --endpoint-file (Join-Path $dir 'desktop-endpoint.json') --projects $project
 if($LASTEXITCODE -ne 0){throw '绑定未完成。请检查上方提示；若安装包过期或已使用，回网页重新下载。'}
 Remove-Item -LiteralPath (Join-Path $PSScriptRoot 'pairing.json') -Force
 $shell=New-Object -ComObject WScript.Shell
 $link=$shell.CreateShortcut((Join-Path ([Environment]::GetFolderPath('Desktop')) 'Codex - Qizhan Remote.lnk'))
 $link.TargetPath=Join-Path $PSHOME 'powershell.exe'
 $link.Arguments='-NoProfile -ExecutionPolicy Bypass -File "'+(Join-Path $dir 'start-desktop.ps1')+'" -BridgePath "'+(Join-Path $dir 'qizhan-desktop-bridge.exe')+'"'
 $link.WorkingDirectory=$dir;$link.Save()
 & (Join-Path $dir 'install-windows.ps1') -AgentPath $agent -ConfigPath $config
 [System.Windows.Forms.MessageBox]::Show("绑定完成，请回网页查看设备状态。`n`n现有 Codex 没有重启。等任务完成后，自行关闭旧桌面，再通过桌面上的 Codex - Qizhan Remote 打开，即可连接桌面会话。",'栖站 · 绑定完成')|Out-Null
} catch {
 Write-Error $_.Exception.Message -ErrorAction Continue
 if(-not $CheckOnly){Add-Type -AssemblyName System.Windows.Forms;[System.Windows.Forms.MessageBox]::Show($_.Exception.Message,'栖站 · 安装提示')|Out-Null}
 exit 1
}
