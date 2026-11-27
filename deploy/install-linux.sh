#!/bin/sh
set -eu
# Run as the user whose Codex runtime is being shared. Never use sudo.
if [ "$(id -u)" = 0 ]; then echo 'Run as your normal Codex user.' >&2; exit 1; fi
agent_source=${1:?Usage: install-linux.sh /path/to/qizhan-agent}
agent_config=${2:-"$HOME/.qizhan-codex/agent.json"}
mkdir -p "$HOME/.local/bin"
install -m 755 "$agent_source" "$HOME/.local/bin/qizhan-agent"
mkdir -p "$HOME/.config/systemd/user"
# Quote systemd paths; reject line breaks/quotes instead of generating unsafe units.
case "$HOME$agent_config" in *'"'*|*'
'*) echo 'Unsupported path characters' >&2; exit 1;; esac
cat > "$HOME/.config/systemd/user/qizhan-codex-agent.service" <<UNIT
[Unit]
Description=Qizhan Codex connection agent
After=network-online.target
[Service]
ExecStart="$HOME/.local/bin/qizhan-agent" run --config "$agent_config"
Restart=on-failure
RestartSec=5
NoNewPrivileges=yes
UMask=0077
[Install]
WantedBy=default.target
UNIT
systemctl --user daemon-reload
systemctl --user enable --now qizhan-codex-agent.service
