#!/bin/sh
set -eu

if [ -z "${USB_AGENT_HOME:-}" ]; then
  if [ -n "${XDG_DATA_HOME:-}" ]; then
    USB_AGENT_HOME="$XDG_DATA_HOME/usb-ai-agent"
  else
    USB_AGENT_HOME="${HOME:-/tmp}/.local/share/usb-ai-agent"
  fi
  export USB_AGENT_HOME
fi

exec /usr/lib/usb-ai-agent/launch.sh "$@"
