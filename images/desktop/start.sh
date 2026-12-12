#!/bin/bash
# Runs the workspace desktop: Xvnc serves display :0 on /tmp/.X11-unix, which the workspace container
# shares, and VNC and noVNC on loopback only, for an SSH port forward. hatch-desktop serves screenshots
# to the hatch API. When any of them exits, so does the container, and the kubelet restarts it.
set -euo pipefail

geometry=${DESKTOP_GEOMETRY:-1280x800}
Xvnc :0 -geometry "$geometry" -depth 24 -nolisten tcp -localhost -interface 127.0.0.1 -rfbport 5900 \
  -SecurityTypes None -AlwaysShared -AcceptSetDesktopSize=0 &
for _ in $(seq 100); do
  [ -S /tmp/.X11-unix/X0 ] && break
  sleep 0.1
done
export DISPLAY=:0
openbox &
websockify --web /usr/share/novnc 127.0.0.1:6080 127.0.0.1:5900 &
hatch-desktop &
wait -n
exit 1
