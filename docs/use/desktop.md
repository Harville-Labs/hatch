# Desktop in a workspace

A desktop workspace has a screen. GUI apps you start in the workspace open on it, an agent sees and drives it with computer use, and you can watch it or take over over VNC. Create one with `create_workspace` and `"desktop": true`, or from [examples/workspace-desktop.yaml](https://github.com/Harville-Labs/hatch/blob/main/examples/workspace-desktop.yaml). You can't add or remove the desktop later.

## What you get

- **A display in a sidecar.** The `desktop` container runs TigerVNC's `Xvnc`, which is an X server and a VNC server in one process, with the Openbox window manager. The screen is 1280x800 at 24-bit color.
- **Apps run in the workspace.** The X socket sits in a volume that the workspace container and the sidecar share at `/tmp/.X11-unix`. Every SSH session has `DISPLAY=:0` set, so `xterm &`, a browser, or your game opens on the desktop.
- **Software rendering.** Graphics are drawn on the CPU, and OpenGL apps use Mesa's llvmpipe software renderer, which the workspace image includes. That is enough for 2D apps, editors, browsers, and light 3D. A [GPU size](../operate/gpu.md) gives the workspace a GPU for CUDA and compute, but the desktop doesn't use it for OpenGL yet: [#75](https://github.com/Harville-Labs/hatch/issues/75).
- **The same limits.** The sidecar requests 100m CPU and 256Mi of memory and is limited to 1 CPU and 1Gi. Its limits count against your quota.

The workspace image has `xdotool`, `xterm`, and the X utilities (`xev`, `xwininfo`, `xprop`). Install anything else your apps need in an image you [build](build-images.md).

## Let an agent use the desktop

The workspace image ships `hatch-computer`, an MCP server that drives the desktop. Run it inside the workspace, over stdio. For Claude Code in the workspace:

```sh
claude mcp add computer -- hatch-computer
```

From a client outside the workspace, run it over SSH:

```sh
claude mcp add computer -- ssh -T dev hatch-computer
```

It has one tool, `computer`, whose arguments follow Anthropic's computer use tool. Coordinates are `[x, y]` in screen pixels from the top left.

| `action` | Arguments | Does |
|---|---|---|
| `screenshot` | | Returns the whole screen as a PNG. |
| `zoom` | `region: [x0, y0, x1, y1]` | Returns that part of the screen at full resolution. |
| `cursor_position` | | Returns the pointer's position as `{"x": ..., "y": ...}`. |
| `mouse_move` | `coordinate` | Moves the pointer. |
| `left_click`, `right_click`, `middle_click` | `coordinate` (optional), `text` (optional) | Clicks once, at `coordinate` or where the pointer is, holding the modifier keys in `text`, such as `shift`. |
| `double_click`, `triple_click` | `coordinate` (optional), `text` (optional) | Clicks the left button two or three times. |
| `left_click_drag` | `start_coordinate`, `coordinate` | Presses the left button at the start, moves to `coordinate`, and releases. |
| `left_mouse_down`, `left_mouse_up` | | Presses or releases the left button where the pointer is. |
| `scroll` | `scroll_direction`, `scroll_amount` (default 3, at most 30), `coordinate` (optional), `text` (optional) | Turns the wheel `up`, `down`, `left`, or `right`. |
| `key` | `text` | Presses keys or chords: `Return`, `ctrl+shift+t`, or several separated by spaces. |
| `hold_key` | `text`, `duration` | Holds the keys down for `duration` seconds, at most 30. |
| `type` | `text` | Types the text, up to 10,000 bytes. |
| `wait` | `duration` | Waits up to 30 seconds. |

Key names are X keysym names, as `xdotool` takes them: `Return`, `Escape`, `Tab`, `BackSpace`, `Page_Up`, `F5`, `a`. `ctrl`, `shift`, `alt`, and `super` are modifiers. The common names `enter`, `esc`, `backspace`, `delete`, `pageup`, `pagedown`, and `cmd` work too.

Every action but `screenshot`, `zoom`, and `cursor_position` returns once it is done. Take a screenshot to see its effect.

For work in a browser alone, a browser MCP server such as [Playwright MCP](https://github.com/microsoft/playwright-mcp) runs headless and needs no desktop. Use the desktop when the agent needs to see a native app, or when you want to watch.

## See the screen from anywhere

The hatch MCP server's `screenshot_workspace` tool returns a running workspace's screen as an image. It works from any MCP client of hatch, such as claude.ai or the Claude app on a phone, without a session in the workspace. It shows the screen only and sends no input. See [MCP tools](mcp.md#screenshot_workspace).

## Watch or take over

In the [web app](web.md), open a desktop workspace's **Desktop** tab, beside **Connect** and **Logs** in its row. It streams the screen live with noVNC and starts view-only. Turn on **Take control** to send your mouse and keyboard to it, on the same screen as the agent. The stream needs no SSH key or port forward: the hatch API carries it to the desktop sidecar, for the workspace's owner only. You can have 2 streams open at a time, and each closes after an hour; select **Reconnect** to open it again. If the connection drops, for example when a proxy closes an idle stream, the tab reopens it by itself, up to three times in a row. View-only is the noVNC client's setting, not a limit the server enforces. Only you can open the stream either way.

From a machine with an SSH key, you can also reach VNC and noVNC directly. They listen only inside the pod, on `localhost:5900` and `localhost:6080`. Reach them through an SSH port forward:

```sh
ssh -L 6080:localhost:6080 dev
```

Then open <http://localhost:6080/vnc.html> in a browser and select **Connect**. For a VNC app, forward `5900` instead and connect it to `localhost:5900`. VNC asks for no password: the SSH login is the authentication. Your mouse and keyboard act on the same screen as the agent, so you can take over at any time.

## Sleep

The desktop doesn't keep a workspace awake. Its processes run in the sidecar, where the workspace's activity reporter doesn't count them. GUI apps started in the workspace are processes there, so they keep it awake like any other process, and an open SSH port forward keeps it awake while you watch. The web app's stream doesn't: it ends in the sidecar. When the workspace sleeps, the desktop and every app on it stop. Files in your home directory stay. See [Sleep and wake](sleep-and-wake.md).
