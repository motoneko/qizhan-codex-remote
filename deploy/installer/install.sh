#!/bin/sh
set -eu
umask 077
cd -- "$(dirname -- "$0")"
package_dir=$(pwd)
if [ "$(id -u)" = 0 ]; then echo '请使用运行 Codex 的普通用户安装，不要使用 sudo。' >&2; exit 1; fi
if [ -f "$HOME/.qizhan-codex/agent.json" ]; then echo '本机已经绑定；原配置未改动。请在网页设备列表查看。' >&2; exit 1; fi
sha256sum -c SHA256SUMS >/dev/null
chmod +x ./qizhan-agent
printf '请输入允许网页访问的项目根目录（绝对路径，不要填写整个主目录）：\n> '
IFS= read -r project
case "$project" in /*) ;; *) echo '需要绝对路径。' >&2; exit 1;; esac
case "$project" in *';'*|*'"'*|*'%'*) echo '目录包含不支持的字符。' >&2; exit 1;; esac
if [ ! -d "$project" ]; then echo '目录不存在。' >&2; exit 1; fi
printf '将共享 %s，并安装当前用户的连接程序。不会启动或重启 Codex。继续？[y/N] ' "$project"
IFS= read -r answer
case "$answer" in y|Y) ;; *) exit 0;; esac
mkdir -p "$HOME/.qizhan-codex" "$HOME/.local/bin"
./qizhan-agent pair --bundle ./pairing.json --projects "$project" --config "$HOME/.qizhan-codex/agent.json"
install -m 755 ./qizhan-agent "$HOME/.local/bin/qizhan-agent"
rm -f ./pairing.json
if command -v systemctl >/dev/null 2>&1 && systemctl --user show-environment >/dev/null 2>&1; then
 sh "$package_dir/install-linux.sh" "$package_dir/qizhan-agent"
else
 if [ -n "${WSL_DISTRO_NAME:-}" ] && command -v powershell.exe >/dev/null 2>&1; then
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File "$(wslpath -w "$package_dir/install-wsl.ps1")" -Distribution "$WSL_DISTRO_NAME" -LinuxUser "$(id -un)" -AgentPath "$HOME/.local/bin/qizhan-agent" -ConfigPath "$HOME/.qizhan-codex/agent.json"
 else
  printf '此系统没有用户级 systemd，请在下次登录后运行：\n%s run\n' "$HOME/.local/bin/qizhan-agent"
 fi
 nohup "$HOME/.local/bin/qizhan-agent" run >> "$HOME/.qizhan-codex/agent.log" 2>&1 </dev/null &
fi
printf '\n绑定完成。返回网页查看连接状态。Codex 需要已经运行并提供共享后台。\n'
