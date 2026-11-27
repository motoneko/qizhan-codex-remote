# 部署与回滚

## 服务端

1. 构建 relay：`go build -o bin/qizhan-relay ./cmd/relay`。
2. `bin/qizhan-relay init --dir private` 生成私密 `relay.env` 与验证器导入文件。不要提交、截图或在日志中打印这些文件。
3. 将 `relay.env` 安装为服务器项目根目录的 `.env`，权限 0600。把同一个 `QIZHAN_GATEWAY_KEY` 安全复制到 portal 的 `CODEX_GATEWAY_KEY`；代理默认目标为 `http://qizhan-codex-remote:8094`。
4. 把私密 `totp-enrollment.txt` 中的 URI 导入你的验证器。验证器数据只交给站点所有者；不设网页自动跳过验证的入口。
5. 使用批准且 CI 成功的提交构建镜像：`docker compose build && docker compose up -d`。网络与 portal 一致。无需暴露端口；所有浏览器入口通过 portal 认证代理。
6. portal 部署必须使用 `docker compose -f compose.yml -f compose.obsidian.yml`，保留只读笔记卷及现有路由。

保留旧镜像标签及两端配置备份；回滚只替换新服务镜像和对应 portal 版本，保留 data 卷、设备令牌及 TOTP 防重放状态。不回滚电脑端指令日志，否则可能破坏去重保障。

## WSL / Linux 连接程序

构建 `go build -o bin/qizhan-agent ./cmd/agent`。网页解锁控制后生成配对码，然后运行：

```
qizhan-agent pair --name 'WSL 工作环境' --projects '/absolute/project/root'
qizhan-agent run
```

配对码从 stdin 输入，长效令牌由程序私密保存。多个根目录用 `;` 分隔，路径必须存在。默认连接现有共享后台；后台未运行时显示诊断，不自动新建替代实例。`deploy/install-linux.sh` 可配置当前用户 systemd 自动启动。没有 systemd 用户总线的 WSL 可使用 `deploy/install-wsl.ps1` 建立当前 Windows 用户的登录启动快捷方式。它只启动连接程序，不启动或重启 Codex 桌面，也不修改电源设置。

## Windows

CI 产物提供 `qizhan-agent.exe` 与 `qizhan-desktop-bridge.exe`。

1. 使用 `deploy/configure-desktop.ps1 -RealCodex <桌面应用资源目录的codex.exe>` 创建 DPAPI 私密配置，不重启桌面。
2. **先获得用户明确批准，等待任务完成，再由用户关闭原桌面。** `deploy/start-desktop.ps1 -BridgePath <桥接exe>` 通过进程级 CODEX_CLI_PATH 启动桌面。若发现桌面已运行则拒绝，不杀进程。
3. 用 `qizhan-agent.exe pair --name 'Windows 桌面' --endpoint-file "$env:USERPROFILE\.qizhan-codex\desktop-endpoint.json" --projects 'C:\your\projects'` 完成配对。
4. `deploy/install-windows.ps1 -AgentPath <agent.exe>` 创建当前用户登录任务。不要使用 SYSTEM 或高权限用户。

桌面更新后需重新检查真实 codex.exe 路径和兼容性。恢复原启动方式只需关闭桥接启动的桌面，然后使用原有快捷方式启动；没有持久修改系统 CODEX_CLI_PATH。撤销网站设备后连接程序将无法再接入。

## 私有 GitHub 仓库

仓库必须保持 Private。使用功能分支与 PR；包含 Linux race / 浏览器、Windows 原生凭据测试和容器检查，全部成功才合入。产物通过私有 Actions artifacts 下载；不能把 GitHub 私有仓库访问令牌放在网站前端。
