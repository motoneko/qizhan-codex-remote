# 栖站 Codex 遥控台

在栖站网页 / 手机 PWA 查看并控制自己电脑上的 Codex 会话。Windows、WSL/Linux 与 macOS 分别配对，代码仍在对应电脑环境执行；VPS 只处理中转、设备认证和短期事件缓冲。

本项目公开发布，原创代码采用 [MIT](LICENSE)，第三方许可见 [THIRD_PARTY_NOTICES](THIRD_PARTY_NOTICES)。运行凭据、设备绑定、个人会话和生产配置不属于仓库内容。项目不打包、不修改 Codex 桌面应用。

## 能力

- 设备在线状态、项目与会话搜索、历史分页、新建 / 恢复 / 重命名 / 归档 / 分叉。
- 实时对话、Markdown / KaTeX / 代码、图片输入、命令输出与文件 diff。
- 当前任务补充指令、停止任务、电脑端执行的待办队列及撤销。
- 单次命令 / 文件审批、权限请求、阻塞式与异步提问、MCP 表单回答。
- 点击切换模型、推理强度和 Fast；交互命令会调用真实接口，不会当作提示词发送。
- 栖站登录隔离、TOTP 二次验证、一次性设备配对、设备撤销。
- 指令去重日志、重连补载、事件溢出后的完整状态同步。
- 移动端布局、PWA、隐私摘要 Web Push；推送需要浏览器支持和用户授权。

## 从网页连接新电脑

在新电脑登录栖站，进入 `/codex/?connect=1` 或点击 **连接新电脑**：

1. 使用原有手机验证器解锁控制，选择 Windows x64、WSL/Linux x64、Linux ARM64、macOS Apple Silicon 或 macOS Intel，填写设备名称。
2. 下载自动填好站点地址和配对信息的 ZIP。整个包解压后，Windows 双击 `install.cmd`；WSL/Linux 在解压目录运行 `bash ./install.sh`；macOS 运行 `bash ./install-macos.sh`。
3. 下载页显示实际 ZIP 文件名，并保留“保存安装包”按钮；浏览器没有自动保存时，可再次保存同一份包，不会生成新配对码。请按 Codex 实际运行环境选择系统：Windows 内的 WSL 需要 Linux 包。
4. 在本机选择允许访问的项目目录。网页会自动区分已绑定、连接程序在线和 Codex 就绪，无需刷新。

“设备与远程控制”弹窗会说明验证码来源及首次导入方法，校验错误直接显示在输入框所在弹窗内。验证码来自手机验证器的 Qizhan / Codex 记录，不是邮件或短信。首次导入使用初始化时保存在原配置电脑的私密二维码/密钥，网页不会公开 TOTP 种子。引导和操作弹窗直接显示完整文字。

## 阅读与控制工作台

- 工具栏支持系统全屏、专注模式和收起设备侧栏；全站导航始终保留。系统全屏不可用时自动铺满当前页面，可用退出按钮或 Esc 返回。手机键盘展开时按可视区域调整工作区。
- 登录后可阅读，输入框旁可直接打开控制解锁；TOTP 解锁后默认有效 7 天，授权仅保存令牌哈希并绑定当前栖站登录，会跨遥控台服务重启保留。可随时手动锁定；退出栖站会立即失去控制权限。离线或解锁过期保留当前草稿。Enter 换行，Ctrl/⌘ + Enter 发送；执行中可以补充指令、排队或停止。
- 显示模型、推理强度、Git 分支、每轮状态和耗时、Markdown/公式/表格、可复制的代码、推理摘要、命令输出/退出码、文件差异、工具结果、搜索及协作任务。计划、修改汇总和 Token 数据按真实事件展示，未上报的用量保持未知。
- 对话按 Codex 的阅读结构展示：用户消息和最终回复直接可见，每轮的执行过程独立折叠。展开过程时才按页读取完整调用，每页 20 条，可加载更早记录。执行中的最新进度在收起时也可见；过程内的命令、推理摘要、文件修改和工具调用默认显示紧凑摘要，点开查看详情，更新不会改变手动折叠状态。终端没有推送时每 5 秒只读同步摘要，仅为已展开的执行中过程补采完整记录；后台页面暂停补采。收起卸载过程界面并保留缓存，最终回复、错误及审批入口保持可见。旧记录没有消息 phase 时，仅将已结束轮次的最后一条无 phase 回复识别为最终回复。
- 本机连接程序 0.3.0 增加当前协议的只读 `thread/items/list` 接口。旧程序需更新才能展开完整过程。本机图片路径不会被当成网站地址加载；原生临时会话缺少历史、旧历史没有计划/用量数据时会保留真实限制。

## 回答提问与交互命令

进入遥控台时默认选择列表中的第一个在线且 Codex 已就绪的设备，并筛选「当前已打开」会话。手动选择设备后，自动刷新不会抢回选择；重新打开页面会恢复在线设备和已打开会话的默认入口。仍可切换到全部近期会话或归档会话，各目录保持折叠与分页加载。

输入框上方直接选择本会话的模型、推理强度、速度档位，也可点击 Fast。选项来自本机 `model/list`；模型没有 Fast 时不显示 Fast 按钮。未知速度显示「未同步」，连接会话后读取真实设置。Fast 可能增加额度消耗，具体以模型目录和上游服务为准；保存速度设置不等于保证上游加速。

支持 `/fast [on|off]`、`/model [模型] [--reasoning=high] [--speed=fast]`、`/reasoning [档位]`、`/status`、`/compact`、`/new`、`/fork`、`/rename 名称`、`/help`。输入 `/` 或点击「命令」查看提示。未知命令保留输入并提示，不发送给模型；未列出的原生终端命令仍在本机使用。

设置通过 `thread/settings/update` 保存到当前会话；执行中同时尝试 `turn/settings/update`。原生版本需要启用对应的步骤切换能力才能应用到当前轮次，失败会明确提示已保存供后续轮次使用；已发出的模型请求不会被重发。审批模式通过下述独立控件设置；不修改开发者指令或全局配置，也不自动重启 Codex。

Codex 提问在对话正文显示选项和自定义回答，支持多题、选中状态、密码题及失败后重试。阻塞式问题按原请求 ID 回答；异步问题使用原生 `send_user_message_question_reply` 格式，执行中直接补充给当前任务，不受普通指令的排队选项影响。已由其他客户端回答的记录会合并去重。

原生摘要历史会省略中途提问、回答及补充指令。支持 `conversation-sync` 的连接程序（0.4.1 起）会为已加载轮次自动分页补齐这些消息；即使中间夹着多页工具调用，也会继续读取到对应回答。核对完成前不显示可提交的旧提问表单，提交回答前再次核对其他客户端是否已经回答。执行中按项目范围只读增量读取，并复查最后一条仍可能变化的消息；已完成的轮次不重复扫描。工具输出仍按需读取，补充指令不会被后续精简历史或执行过程分页覆盖。旧版连接程序保留原有提问分页功能；更新本机连接程序才能启用完整同步。问题正文、回答不写入浏览器持久存储或操作日志。

这些交互需要连接程序 **0.4.0**。已绑定设备升级时只替换安装包内的 `qizhan-agent`（Windows 为 `.exe`），保留原 `agent.json`、日志和项目授权，再重新运行连接程序；不要删除配置或重新配对。只重启连接程序不会停止 Codex，但连接程序原有排队任务会按既有安全规则暂停，需在网页确认。macOS 终端/桌面的私密配置路径保持原样。旧连接程序保留阅读能力并显示升级提示。

## 会话审批模式与 agy 模型设置

连接程序 **0.6.0** 增加 `session-controls` 能力。新建会话可选择审批模式，已有会话也可在输入框上方（手机端在“模型与推理”弹窗）修改；需先解锁控制，任务空闲后操作。

- Codex：只读、标准（工作区可写，越界请求审批）、YOLO（`never` + `dangerFullAccess`，等效 `--yolo`）。原生 `thread/settings/updated` 通知确认实际策略，适配尚无历史文件的新会话；读取不到时显示未确认，不推断已开启。
- agy：默认、接受编辑、Auto、Plan，以及 Dangerous。Dangerous 使用官方 `--dangerously-skip-permissions` ACP 进程加载同一个会话，关闭时恢复普通进程与所选审批模式。切换保留模型与推理选项，策略私密持久化；失败不将会话路由到未确认的执行器。
- agy 模型与推理：读取原生 `configOptions` 的 `model`、`thought_level`，通过 `session/set_config_option` 修改。模型切换后采用原生返回的新推理档位，不硬编码模型清单。Fast 仍仅属于 Codex。

这些设置作用于当前远程执行会话；agy 不会修改另一个已经打开的终端进程的启动参数。选择免审批允许当前电脑用户权限下的文件和命令操作，业务提问仍可回答。分享访客不能改变会话审批/模型配置，也不能访问本机全局配置。旧连接程序显示升级提示；保留原配置和绑定更新即可。

`QIZHAN_TEST_CODEX_CONTROLS=unix:///.../app-server-control.sock` 和 `QIZHAN_TEST_AGY_CONTROLS=/path/to/agy` 可启用原生设置往返测试：仅创建临时会话并切换设置，不发送模型任务、不触碰现有会话。

### 新会话默认值

连接程序 0.5.3 起，网页“创建会话”、`/new` 和协作房间通过 `thread/start` 创建的新会话默认免审批：Codex 使用 `approvalPolicy=never`、`sandbox=danger-full-access`（`--yolo` 等效设置）；agy 通过官方 `agy acp --stdio --dangerously-skip-permissions` 运行。模型向用户提出的业务问题仍正常显示。

agy 为免审批会话使用独立 ACP 进程，其他会话走普通 ACP 进程。开启免审批的会话 ID 私密记录保存在连接程序 journal 同目录的 `.unrestricted-sessions` 文件，重连、重启后继续按原策略加载。不要删掉这份记录；不修改原生 CLI 全局配置，也不重启终端中已有的任务。免审批会话能以电脑当前用户权限操作文件和网络；授权项目目录仍用于限制网页可选的项目和可访问的会话。

已回答的异步问题只保留上方回答记录，底部不再保留“已回答”卡片；原始问题可在折叠过程里查看。命令审批完成或所属任务终止后清理对应待办，其他会话与轮次的审批不受影响。

## 设备与会话浏览

首次打开优先选择在线且 Codex 就绪的设备；手动选择后保留选择。页面保留栖站全站导航，导航内容从已认证的 `/portal-api/navigation` 读取。

会话按最后更新时间筛选，仅显示最近 30 天活跃的授权会话；未归档、当前已打开和已归档均使用此规则。先读取目录名与数量，各目录默认折叠，展开后才向本机请求会话，每页最多 5 条，上一页/下一页替换当前列表。“当前已打开”查询同一后台加载的会话，不会恢复或启动其他会话。

本机连接程序需更新到支持 `bridge/projects` 的 0.2.0；旧程序会显示升级提示。目录快照只在本机保存 5 分钟、最多 4 份，过期后点击刷新会话；每次扫描最多 10,000 条元数据，最多保留 5,000 条/4 MiB，超过上限会明确报错，请缩小搜索范围。会话内容不会因展开目录而读取。


WSL Windows 挂载盘的路径别名按实际文件系统身份识别，Linux 大小写敏感的不同目录及符号链接越界仍会拒绝。Windows 桌面、其他 WSL 发行版与独立后台的会话需切换对应设备。Codex 不提供 ephemeral 临时会话的历史读取接口，页面会明确标注此限制，不将空历史冒充已同步内容。

安装包只携带 **10 分钟有效、单次使用**的配对凭据，不能转发；不包含站点密码、TOTP 种子或长期设备令牌。取消或重新下载会使旧包失效。安装器不会覆盖已有配对配置，也不会关闭或重启 Codex。Windows 桌面仍需等待任务完成后，由用户通过创建的快捷方式重新打开。Windows 和 WSL 需分别绑定。

Windows 程序未作商业签名；请验证下载来源，无需关闭系统安全防护。连接电脑之前需自行安装并登录 Codex。网页包支持上述五个平台，未提供 Windows ARM 安装包。macOS 文件未做 Apple 公证；系统拦截时，确认来源后在「系统设置 → 隐私与安全」允许本次运行，不关闭系统安全防护。

## macOS 连接

Apple Silicon（M 系列）和 Intel 分别提供原生安装包。安装器让你选择终端或桌面模式；两种模式若同时需要，应分别下载配对并命名。终端使用现有 Codex 共享 socket；桌面提供 `Codex - Qizhan Remote.command` 启动器，安装不启动或重启 Codex。等现有任务结束并自行退出桌面后再运行启动器。

配置分别保存在 `~/.qizhan-codex/mac-terminal/` 与 `~/.qizhan-codex/mac-desktop/`，各自通过 `~/Library/LaunchAgents/com.motoneko.qizhan-codex-{terminal,desktop}.plist` 随用户登录启动。无需 sudo，不修改应用包、模型或密钥配置。已绑定环境不会被覆盖。桌面后台须支持带认证的 WebSocket 参数，缺少支持时安装会停止并提示升级。

CI 在 macOS 原生运行 Go 协议测试、安装包完整性/错误架构/过期凭据检测、LaunchAgent 参数与权限验证，以及模拟应用的启动器测试。真实 Codex macOS 桌面的首次配对仍需在用户的 Mac 上验证。

## 接入边界

WSL 默认连接现有 `~/.codex/app-server-control/app-server-control.sock`，不会另起后台冒充原会话。Windows / macOS 当前桌面版以私有 stdio 启动 Codex，无法直接附加；`desktop-bridge` 保留桌面启动参数，把**下一次启动**的同一个后台转换为带认证的 loopback WebSocket，并保持原来的 stdio 界面。桌面与网页因此连接同一实例。

已有 Windows 桌面必须在用户批准、任务完成后关闭并从桥接启动器打开。此项目不会强杀或重启已有桌面。原生桌面工具、特定插件的客户端回调需要实际桌面参与；未知类型请求留在原生端处理，不伪造成功。Codex 协议仍在变化，兼容性以实机报告为准。

## 本地开发

需要 Go 1.27、Node 24。`npm ci && npm run build`，`go test ./...`。运行 `go run ./cmd/test-fixture` 后，用 `npm run test:browser` 执行浏览器集成测试。fixture 只绑定 loopback，不包含在生产二进制或容器中。

真实 Codex 测试：`go run ./cmd/probe`。它连接现有后台，在临时项目中创建一个专用测试会话，发送简短测试消息，验证双客户端事件、重连历史，再归档该测试会话。不会操控其他现有会话；测试会消耗少量模型额度。

## 安装和部署

详见 [部署与回滚](docs/DEPLOY.md)、[架构和安全](docs/ARCHITECTURE.md)、[验收记录](docs/ACCEPTANCE.md)。网站入口 `/codex/`，需要个人站的签名反向代理，不能把服务直接公开给浏览器。

所有功能变更使用 PR，最新提交的测试、浏览器与容器 CI 全部通过后才允许合并、部署。Windows 桌面的首次重启始终由用户明确批准。

### Remote console loading

The console bundles use content-hashed filenames and build-time Brotli/gzip
compression. KaTeX, Markdown parsing and syntax highlighting are loaded only when
conversation text is displayed. The Animal Island theme and Nunito remain;
Chinese text uses platform fonts instead of downloading full CJK font families.
The initial module graph is preloaded to avoid an extra module discovery trip.
Session/device requests and independent device initialization reads run together.

Assets use `private, no-cache` with ETags: browsers revalidate on every use, and
both gateway and relay authenticate **before** returning 304. HTML, service
workers, API responses and transcripts remain `no-store`; the worker does not
cache them. The portal gateway and its HAProxy `remote_cache.py` rule must be
updated together for this revalidation policy to reach the browser. This update
requires only the server relay, not reinstalling or restarting desktop agents.
`tests/performance.mjs` checks the initial size budget, lazy rendering, absence of
large CJK downloads, real browser revalidation and access after logout.

## agy / Antigravity 遥控台

栖站 `/agy/` 进入 `/codex/?provider=agy`，共享已登录身份、七天控制授权和安全中转，设备与 Codex 分开显示。连接程序配置 `provider: "agy"` 后启动本机 `agy acp --stdio`；不开放本机端口，不复制 Google 凭据。网页新建的会话单独使用带 `--dangerously-skip-permissions` 的 ACP 进程，规则见上文。需先在本机安装并登录 agy。

使用独立配置：`qizhan-agent pair --provider agy --config ~/.qizhan-agy/agent.json --projects '/允许的项目目录'`，配对码在终端提示时输入；启动 `qizhan-agent run --config ~/.qizhan-agy/agent.json`。可用 `--agy-binary /absolute/path/agy` 指定二进制。

支持按目录查看近期保存会话、加载历史、新建会话、文本与原生斜杠指令、实时回复及工具过程、按轮折叠、任务排队、停止和单次权限批准/拒绝。模型及推理档位来自原生配置选项，可通过页面修改；不把 Codex Fast、归档等不兼容操作伪装成可用。默认“当前已打开”同时包含本机 agy 终端会话和本连接程序已加载的 ACP 会话。0.5.1+ 从 `~/.gemini/antigravity-cli/presence/` 的有效操作系统占用锁发现终端会话，忽略退出后遗留文件，并继续按授权项目目录过滤。0.5.2+ 在有效占用锁存在时只读本机 `conversation_summaries.db` 的原生摘要执行状态（兼容 ACP 列表清空冗余状态列的行为），每 2 秒同步运行中/空闲及关闭变化，不读取正文或凭据。数据库缺失、版本不兼容或状态未知时仍显示“状态未上报”，不猜测空闲；已退出进程的遗留执行状态不会继续显示运行中。连接程序自身任务状态优先。CLI 已保存历史可恢复，但不宣称接管另一个终端中正在执行的进程。避免同时在两个客户端向同一个会话发送任务。

`QIZHAN_TEST_AGY=/path/to/agy` 可启用 `TestACPReal`，仅创建临时测试会话，验证免审批写入测试文件和固定回复，不打印个人会话内容。

### Collaboration workspace and code-review operations

Agent 0.5.4 advertises `async-review-workspaces` and `inline-review-comments`. `bridge/workspace/start` accepts a durable background allocation; `bridge/workspace/status` returns queued/preparing/ready/failed/interrupted without holding the normal RPC mutex. Checkout is bounded to ten minutes, allocations are serialized locally, and only two can be active/queued. Restarted incomplete operations are not replayed; use a new isolated directory for an explicit retry. Only allocation metadata is persisted.

The typed `review-comment` repository operation requires write authorization and local Git credentials. It checks the PR head, validates a relative path and a diff-side line, reads the quoted code directly from the locked Git object, and posts an anchored comment. The API contracts are documented by [GitHub](https://docs.github.com/en/rest/pulls/comments#create-a-review-comment-for-a-pull-request) and [GitCode](https://docs.gitcode.com/docs/apis/post-api-v-5-repos-owner-repo-pulls-number-comments/). `review-comments` reads the corresponding inline comments for marker-based reconciliation; ordinary discussion comments remain a separate operation for older clients.
