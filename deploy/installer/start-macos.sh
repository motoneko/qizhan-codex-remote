#!/bin/bash
# Start only at the user's request; never quit/restart an existing desktop app.
set -eu
qizhan_home=${QIZHAN_INSTALL_HOME:-$HOME}
config="$qizhan_home/.qizhan-codex/mac-desktop/desktop.json"
app_exec=$(/usr/bin/plutil -extract appExecutable raw -o - "$config")
bridge="$qizhan_home/.local/bin/qizhan-desktop-bridge"
[ -x "$app_exec" ] && [ -x "$bridge" ] || { echo '桌面应用或连接程序不存在，请检查安装路径。' >&2; exit 1; }
if /bin/ps -axww -o comm= | /usr/bin/grep -Fx -- "$app_exec" >/dev/null; then
 echo '请等待现有任务结束并自行退出 Codex 桌面，再使用这个启动器。不会自动关闭正在运行的应用。' >&2
 exit 1
fi
nohup /usr/bin/env CODEX_CLI_PATH="$bridge" QIZHAN_DESKTOP_CONFIG="$config" "$app_exec" >/dev/null 2>&1 </dev/null &
printf '已请求启动桌面应用。请回到栖站检查设备是否就绪。\n'
