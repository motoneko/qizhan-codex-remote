#!/bin/bash
set -eu
cd -- "$(dirname -- "$0")"
bash ./install-macos.sh
printf '\n按回车关闭窗口。'
read -r _
