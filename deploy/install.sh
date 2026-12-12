#!/bin/sh
set -eu
cd "$(dirname "$0")"
if [ "$(id -u)" != 0 ]; then echo "Run with sudo" >&2; exit 1; fi
case "$(dpkg --print-architecture)" in
  armhf) bin=train-monitor-arm ;;
  arm64) bin=train-monitor-arm64 ;;
  *) echo "Expected 32-bit or 64-bit Raspberry Pi OS" >&2; exit 1 ;;
esac
if [ ! -f "../bin/$bin" ]; then echo "Missing bin/$bin. Build with make pi first." >&2; exit 1; fi
if [ ! -f /etc/default/train-monitor ]; then
  fb=${1:-/dev/fb1}
  case "$fb" in
    /dev/fb[0-9]) test -c "$fb" || { echo "No $fb. Specify the display device or use web." >&2; exit 1; } ;;
    web) fb="" ;;
    *) echo "Use /dev/fb0, /dev/fb1 or web" >&2; exit 1 ;;
  esac
  umask 077
  printf 'FRAMEBUFFER=%s\nLISTEN=:8080\n# MONITOR_PASSWORD=change-me\n# BACKLIGHT=/sys/class/backlight/your-device\n' "$fb" > /etc/default/train-monitor
fi
install -m 0755 "../bin/$bin" /usr/local/bin/train-monitor
install -m 0644 train-monitor.service /etc/systemd/system/train-monitor.service
systemctl daemon-reload
systemctl enable train-monitor.service
systemctl restart train-monitor.service
printf 'Settings on your LAN: http://%s.local:8080\n' "$(hostname)"
systemctl status train-monitor.service --no-pager
