# 部署与回滚

## 服务端

1. 构建 relay：`go build -o bin/qizhan-relay ./cmd/relay`。
2. `bin/qizhan-relay init --dir private` 生成私密 `relay.env` 与验证器导入文件。不要提交、截图或在日志中打印这些文件。
3. 将 `relay.env` 安装为服务器项目根目录的 `.env`，权限 0600。把同一个 `QIZHAN_GATEWAY_KEY` 安全复制到 portal 的 `CODEX_GATEWAY_KEY`；代理默认目标为 `http://qizhan-codex-remote:8094`。
4. 把私密 `totp-enrollment.txt` 中的 URI 导入你的验证器。验证器数据只交给站点所有者；不设网页自动跳过验证的入口。
5. 使用批准且 CI 成功的提交构建镜像：`docker compose build && docker compose up -d`。网络与 portal 一致。无需暴露端口；所有浏览器入口通过 portal 认证代理。
6. portal 部署必须使用 `docker compose -f compose.yml -f compose.obsidian.yml`，保留只读笔记卷及现有路由。

保留旧镜像标签及两端配置备份；回滚只替换新服务镜像和对应 portal 版本，保留 data 卷、设备令牌及 TOTP 防重放状态。不回滚电脑端指令日志，否则可能破坏去重保障。

## 网页安装包

生产镜像会从同一份源码交叉构建 Windows x64、Linux x64、Linux ARM64 的连接程序，包含安装引导、MIT 和第三方许可，以及文件 SHA-256 清单。模板随镜像放在 `/clients`（`QIZHAN_DOWNLOADS`），不会把 GitHub 私有访问令牌交给浏览器。独立运行 relay 时先执行 `go run ./cmd/package-clients`，默认读取 `bin/installers`。

`GET /codex/api/installers` 仅返回已登录用户可用的包信息；`POST /codex/api/install/download` 还要求有效 TOTP 控制授权与同源请求。服务端生成短期 `pairing.json`，浏览器校验整个 ZIP 的 SHA-256 后下载。配对状态绑定当前站点会话；下载模板和个性化安装包都不能通过静态目录绕过登录访问。个性化包不缓存、不提交至 GitHub、不用于 CI artifacts。

Windows 安装器自动定位 Store 版 Codex，使用文件夹选择器收集项目范围，再创建 DPAPI 配置、当前用户启动任务（不可用时退回登录快捷方式）和 Codex 桥接启动快捷方式。它不执行桌面重启。WSL/Linux 使用普通用户的终端引导，优先用户级 systemd；WSL 无用户总线时建立 Windows 登录快捷方式。其他没有用户总线的 Linux 环境会明确提示下次登录需手动启动。

安装包过期、取消或 relay 重启后，直接回页面重新下载。已经完成配对的设备不受短期安装包过期影响。已有配置需要由所有者撤销旧设备并处理本机配置后才能重新绑定，安装器不会静默替换设备身份。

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

## GitHub 发布

仓库公开发布，代码采用 MIT。使用功能分支与 PR；包含 Linux race / 浏览器、Windows 原生凭据测试和容器检查，全部成功才合入。构建产物通过 GitHub Actions artifacts 下载；运行凭据、生产配置和个性化配对包不得上传。不能把 GitHub 访问令牌放在网站前端。
