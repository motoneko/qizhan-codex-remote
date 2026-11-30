栖站 Codex 连接程序

1. 在新机器解压整个安装包；不要直接在压缩包内运行。
2. Windows：双击 install.cmd，选择允许访问的项目目录并确认安装。
   WSL / Linux：在解压目录的终端执行 bash ./install.sh，不要使用 sudo。
   macOS：在解压目录执行 bash ./install-macos.sh，选择终端或桌面模式。
3. 回到网页的“连接新电脑”查看实时绑定与连接状态。

pairing.json 是 10 分钟有效、只能使用一次的绑定凭据。不要分享或上传安装包。
过期后回网页重新下载。已绑定的电脑不会被安装器覆盖。
验证码仍使用你原有的手机验证器；新电脑不需要重新设置验证器。

Windows 安装器会自动查找已安装的 Codex 桌面应用，创建桌面“Codex - Qizhan Remote”快捷方式。
安装不会关闭或重启现有 Codex。等任务完成并自行确认后，关闭旧桌面，再使用该快捷方式打开。
WSL 与 Windows 是独立运行环境，需要在网页分别下载与绑定。

连接程序只主动连接你的栖站，不开放电脑的公网端口。
代码和项目保留在电脑；只共享安装时选中的项目目录。
网页“设备与远程控制”可以撤销设备；安装程序不会修改原 Codex 的模型或密钥配置。

原创代码采用 MIT 许可证；第三方许可随包附带。
Windows 文件未进行商业代码签名；请确认下载来自自己的栖站，不要关闭系统安全防护。

macOS 支持 Apple Silicon 与 Intel；请下载对应机器架构的包。终端和桌面分别绑定。
使用本用户 LaunchAgent 登录后启动，配置在 ~/.qizhan-codex/mac-terminal/ 或 mac-desktop/。
桌面安装只创建 Codex - Qizhan Remote.command 启动器，等任务结束并自行退出 Codex 后打开。
Mac 程序未做 Apple 公证；如被拦截，确认来源后在系统设置的隐私与安全中允许本次运行。
