# 栖站 Codex 遥控台

在栖站网页 / 手机 PWA 查看并控制自己电脑上的 Codex 会话。Windows 与 WSL 分别配对，代码仍在对应电脑环境执行；VPS 只处理中转、设备认证和短期事件缓冲。

仓库保持 **Private**。原创代码采用 [MIT](LICENSE)，第三方许可见 [THIRD_PARTY_NOTICES](THIRD_PARTY_NOTICES)。私有可见性不意味着已经公开开源。项目不打包、不修改 Codex 桌面应用。

## 能力

- 设备在线状态、项目与会话搜索、历史分页、新建 / 恢复 / 重命名 / 归档 / 分叉。
- 实时对话、Markdown / KaTeX / 代码、图片输入、命令输出与文件 diff。
- 当前任务补充指令、停止任务、电脑端执行的待办队列及撤销。
- 单次命令 / 文件审批、权限请求、结构化问题与 MCP 表单回答。
- 栖站登录隔离、TOTP 二次验证、一次性设备配对、设备撤销。
- 指令去重日志、重连补载、事件溢出后的完整状态同步。
- 移动端布局、PWA、隐私摘要 Web Push；推送需要浏览器支持和用户授权。

## 从网页连接新电脑

在新电脑登录栖站，进入 `/codex/?connect=1` 或点击 **连接新电脑**：

1. 使用原有手机验证器解锁控制，选择 Windows x64、WSL/Linux x64 或 Linux ARM64，填写设备名称。
2. 下载自动填好站点地址和配对信息的 ZIP。整个包解压后，Windows 双击 `install.cmd`；WSL/Linux 在解压目录运行 `bash ./install.sh`。
3. 在本机选择允许访问的项目目录。网页会自动区分已绑定、连接程序在线和 Codex 就绪，无需刷新。

安装包只携带 **10 分钟有效、单次使用**的配对凭据，不能转发；不包含站点密码、TOTP 种子或长期设备令牌。取消或重新下载会使旧包失效。安装器不会覆盖已有配对配置，也不会关闭或重启 Codex。Windows 桌面仍需等待任务完成后，由用户通过创建的快捷方式重新打开。Windows 和 WSL 需分别绑定。

Windows 程序未作商业签名；请验证下载来源，无需关闭系统安全防护。连接电脑之前需自行安装并登录 Codex。当前网页包支持上述三个平台，未提供 macOS 或 Windows ARM 安装包。

## 接入边界

WSL 默认连接现有 `~/.codex/app-server-control/app-server-control.sock`，不会另起后台冒充原会话。Windows 当前桌面版以私有 stdio 启动 Codex，无法直接附加；`desktop-bridge` 保留桌面启动参数，把**下一次启动**的同一个后台转换为带认证的 loopback WebSocket，并保持原来的 stdio 界面。桌面与网页因此连接同一实例。

已有 Windows 桌面必须在用户批准、任务完成后关闭并从桥接启动器打开。此项目不会强杀或重启已有桌面。原生桌面工具、特定插件的客户端回调需要实际桌面参与；未知类型请求留在原生端处理，不伪造成功。Codex 协议仍在变化，兼容性以实机报告为准。

## 本地开发

需要 Go 1.27、Node 24。`npm ci && npm run build`，`go test ./...`。运行 `go run ./cmd/test-fixture` 后，用 `npm run test:browser` 执行浏览器集成测试。fixture 只绑定 loopback，不包含在生产二进制或容器中。

真实 Codex 测试：`go run ./cmd/probe`。它连接现有后台，在临时项目中创建一个专用测试会话，发送简短测试消息，验证双客户端事件、重连历史，再归档该测试会话。不会操控其他现有会话；测试会消耗少量模型额度。

## 安装和部署

详见 [部署与回滚](docs/DEPLOY.md)、[架构和安全](docs/ARCHITECTURE.md)、[验收记录](docs/ACCEPTANCE.md)。网站入口 `/codex/`，需要个人站的签名反向代理，不能把服务直接公开给浏览器。

所有功能变更使用 PR，最新提交的测试、浏览器与容器 CI 全部通过后才允许合并、部署。Windows 桌面的首次重启始终由用户明确批准。
