#!/bin/bash
set -eu
umask 077
cd -- "$(dirname -- "$0")"
package_dir=$(pwd)
[ "$(uname -s)" = Darwin ] || { echo '此安装器需要 macOS。' >&2; exit 1; }
[ "$(id -u)" != 0 ] || { echo '请使用运行 Codex 的普通用户，不要使用 sudo。' >&2; exit 1; }
/usr/bin/shasum -a 256 -c SHA256SUMS >/dev/null
chmod +x ./qizhan-agent ./qizhan-desktop-bridge
./qizhan-agent check-package --bundle ./pairing.json
if [ "${1:-}" = --check-only ]; then
 echo 'PASS package integrity and pairing metadata; no installation performed.'
 exit 0
fi
qizhan_home=${QIZHAN_INSTALL_HOME:-$HOME}
printf '选择要连接的 Codex 环境：\n1. 终端 CLI（已打开的共享后台）\n2. 桌面应用（通过专用启动器打开）\n> '
IFS= read -r mode
case "$mode" in 1) mode=terminal;; 2) mode=desktop;; *) echo '请选择 1 或 2。' >&2; exit 1;; esac
private_dir="$qizhan_home/.qizhan-codex/mac-$mode"
config="$private_dir/agent.json"
label="com.motoneko.qizhan-codex-$mode"
plist="$qizhan_home/Library/LaunchAgents/$label.plist"
[ ! -e "$config" ] && [ ! -e "$plist" ] || { echo '这个环境已绑定或存在启动配置，原文件未改动。' >&2; exit 1; }
printf '请输入允许访问的项目根目录（绝对路径）：\n> '
IFS= read -r project
case "$project" in /*) ;; *) echo '需要绝对路径。' >&2; exit 1;; esac
case "$project" in *';'*) echo '目录名称不能包含分号。' >&2; exit 1;; esac
[ -d "$project" ] || { echo '项目目录不存在。' >&2; exit 1; }
if [ "$mode" = desktop ]; then
 app_bundle=''
 for candidate in /Applications/Codex.app /Applications/ChatGPT.app "$qizhan_home/Applications/Codex.app" "$qizhan_home/Applications/ChatGPT.app"; do
  if [ -d "$candidate" ] && [ "$(/usr/bin/plutil -extract CFBundleIdentifier raw -o - "$candidate/Contents/Info.plist" 2>/dev/null || true)" = com.openai.codex ]; then app_bundle=$candidate; break; fi
 done
 if [ -z "$app_bundle" ]; then printf '没有找到 Codex 桌面应用，请输入 .app 的绝对路径：\n> '; IFS= read -r app_bundle; fi
 [ -d "$app_bundle/Contents" ] || { echo '桌面应用路径无效。' >&2; exit 1; }
 app_bundle=$(cd -- "$app_bundle" && pwd -P)
 app_name=$(/usr/bin/plutil -extract CFBundleExecutable raw -o - "$app_bundle/Contents/Info.plist")
 app_exec="$app_bundle/Contents/MacOS/$app_name"
 real_codex=''
 for candidate in "$app_bundle/Contents/Resources/codex" "$app_bundle/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex"; do
  if [ -x "$candidate" ]; then real_codex=$candidate; break; fi
 done
 [ -x "$app_exec" ] && [ -n "$real_codex" ] || { echo '当前桌面版本的文件布局不受支持，应用未改动。' >&2; exit 1; }
 server_help=$("$real_codex" app-server --help)
 printf '%s' "$server_help" | grep -q -- '--ws-auth' || { echo '桌面后台缺少安全连接接口，请先更新 Codex。' >&2; exit 1; }
 printf '%s' "$server_help" | grep -q -- '--ws-token-sha256' || { echo '桌面后台缺少安全连接接口，请先更新 Codex。' >&2; exit 1; }
fi
printf '将共享 %s，并安装本用户登录后启动的连接程序。不会启动或重启 Codex。继续？[y/N] ' "$project"
IFS= read -r answer
case "$answer" in y|Y) ;; *) exit 0;; esac
mkdir -p "$private_dir" "$qizhan_home/.local/bin" "$qizhan_home/Library/LaunchAgents"
chmod 700 "$private_dir"
if [ "$mode" = desktop ]; then
 desktop_config="$private_dir/desktop.json"
 [ ! -e "$desktop_config" ] || { echo '已有桌面配置，未覆盖。' >&2; exit 1; }
 pending_config=$(mktemp "$private_dir/desktop.XXXXXX")
 trap 'rm -f "$pending_config"' EXIT
 /usr/bin/plutil -create json "$pending_config"
 /usr/bin/plutil -insert realCodex -string "$real_codex" "$pending_config"
 /usr/bin/plutil -insert endpointFile -string "$private_dir/desktop-endpoint.json" "$pending_config"
 /usr/bin/plutil -insert appExecutable -string "$app_exec" "$pending_config"
 chmod 600 "$pending_config"
 ./qizhan-agent pair --bundle ./pairing.json --projects "$project" --config "$config" --endpoint-file "$private_dir/desktop-endpoint.json"
 mv "$pending_config" "$desktop_config"
 trap - EXIT
 install -m 755 ./qizhan-desktop-bridge "$qizhan_home/.local/bin/qizhan-desktop-bridge"
 mkdir -p "$qizhan_home/Desktop"
 install -m 755 ./start-macos.sh "$qizhan_home/Desktop/Codex - Qizhan Remote.command"
else
 codex_dir=${CODEX_HOME:-$HOME/.codex}
 ./qizhan-agent pair --bundle ./pairing.json --projects "$project" --config "$config" --endpoint "unix://$codex_dir/app-server-control/app-server-control.sock"
fi
install -m 755 ./qizhan-agent "$qizhan_home/.local/bin/qizhan-agent"
rm -f ./pairing.json
bash "$package_dir/macos-launchagent.sh" "$label" "$qizhan_home/.local/bin/qizhan-agent" "$config" "$private_dir/agent.log" "$plist"
if ! /bin/launchctl bootstrap "gui/$(id -u)" "$plist"; then
 printf '配对已保存，但自动启动未完成。可在当前用户终端运行：\n"%s" run --config "%s"\n' "$qizhan_home/.local/bin/qizhan-agent" "$config" >&2
 exit 1
fi
printf '\n绑定完成，请回网页检查连接状态。\n'
if [ "$mode" = desktop ]; then printf '等现有任务结束并自行退出桌面后，打开桌面上的 Codex - Qizhan Remote.command。\n'; else printf '终端 Codex 需要已启动并提供共享后台。\n'; fi
