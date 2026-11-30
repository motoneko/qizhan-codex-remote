#!/bin/sh
# Write a plist with typed arguments, never interpolate paths into XML or shell code.
set -eu
umask 077
[ "$#" = 5 ] || { echo 'usage: label executable config log plist' >&2; exit 1; }
label=$1; executable=$2; config=$3; log=$4; plist=$5
[ ! -e "$plist" ] || { echo 'LaunchAgent already exists; left unchanged.' >&2; exit 1; }
/usr/bin/plutil -create xml1 "$plist"
/usr/bin/plutil -insert Label -string "$label" "$plist"
/usr/bin/plutil -insert ProgramArguments -json '[]' "$plist"
/usr/bin/plutil -insert ProgramArguments.0 -string "$executable" "$plist"
/usr/bin/plutil -insert ProgramArguments.1 -string run "$plist"
/usr/bin/plutil -insert ProgramArguments.2 -string --config "$plist"
/usr/bin/plutil -insert ProgramArguments.3 -string "$config" "$plist"
/usr/bin/plutil -insert RunAtLoad -bool true "$plist"
/usr/bin/plutil -insert KeepAlive -bool true "$plist"
/usr/bin/plutil -insert ThrottleInterval -integer 10 "$plist"
/usr/bin/plutil -insert ProcessType -string Background "$plist"
/usr/bin/plutil -insert StandardOutPath -string "$log" "$plist"
/usr/bin/plutil -insert StandardErrorPath -string "$log" "$plist"
chmod 600 "$plist"
/usr/bin/plutil -lint "$plist" >/dev/null
