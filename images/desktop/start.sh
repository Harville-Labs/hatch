#!/bin/bash
# Runs the workspace desktop: Xvnc serves display :0 on /tmp/.X11-unix, which the workspace container
# shares, and VNC and noVNC on loopback only, for an SSH port forward. hatch-desktop serves screenshots
# and the VNC stream to the hatch API. It starts last, once Xvnc and websockify listen, so its port is
# the container's readiness. When any of them exits, so does the container, and the kubelet restarts it.
set -euo pipefail

wait_for() {
  local what=$1
  shift
  for _ in $(seq 300); do
    "$@" 2>/dev/null && return
    sleep 0.1
  done
  echo "$what didn't start within 30 seconds" >&2
  exit 1
}

geometry=${DESKTOP_GEOMETRY:-1280x800}
Xvnc :0 -geometry "$geometry" -depth 24 -nolisten tcp -localhost -interface 127.0.0.1 -rfbport 5900 \
  -SecurityTypes None -AlwaysShared -AcceptSetDesktopSize=0 &
wait_for Xvnc test -S /tmp/.X11-unix/X0
export DISPLAY=:0
openbox &
websockify --web /usr/share/novnc 127.0.0.1:6080 127.0.0.1:5900 &
wait_for websockify bash -c 'exec 3<>/dev/tcp/127.0.0.1/6080'
hatch-desktop &
wait -n
exit 1
