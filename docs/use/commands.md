# Run commands over MCP

An agent connected to hatch's [MCP server](mcp.md) can do its whole job in a workspace without SSH or a key of its own: run commands, answer prompts, edit files, and follow a server's output. That suits an orchestrator, a chat app or a CI job that only speaks MCP. SSH stays the way in for people, editors, git and port forwarding.

| Tool | Does |
|---|---|
| `run_command` | Runs a shell command and answers its output and exit code. |
| `get_command` | Shows a command, waits for it, follows its new output, or stops it. |
| `send_input` | Types into a command that runs on a terminal. |
| `list_commands` | Lists the latest commands, to find one whose id you lost. |
| `read_file` | Reads a file by line or by byte, in parts when it is long. |
| `edit_file` | Replaces exact text in a file. |
| `write_file` | Writes a file, or appends to it. |

`run_command` and the file tools name their `workspace`. One that is asleep wakes first, if your [quota](limits.md#a-sleeping-workspace-may-not-wake-while-others-run) has room. `get_command`, `send_input` and `list_commands` never wake one.

## Run a command

```json
{"workspace": "dev", "command": "npm ci && npm test", "directory": "work/app"}
```

`bash` runs it as the workspace's user, with the same `PATH` and credentials as an SSH session. `directory` is absolute or under the home directory. Each command gets a new shell, so a `cd` in one doesn't reach the next.

| Input | Does |
|---|---|
| `stdin` | Text to feed the command, up to 512 KiB, followed by end of input. Without it the command gets no input. |
| `separateStderr` | Answers stderr in a field of its own. By default it is mixed into `output` in the order the command wrote it. |
| `waitFor` | Answers as soon as the output matches a regular expression. See [Start a server](#start-a-server). |
| `terminal` | Runs it on a terminal. See [Answer prompts](#answer-prompts). |

The answer holds `state`, `exitCode`, `output` and an `id`. A long output keeps its start and end, about 40 KB together, and `omittedBytes` counts what is left out. `outputFile` names the file that holds all of it, for `read_file`. `warning` says when an answer may lack something, and what to do. Terminal colors and control characters are removed from `output`.

## Run one in the background

`run_command` answers when the command finishes, or after `wait` seconds: 45 unless you set it, and 60 at most. A command that still runs then keeps running, with `state` `running`:

- `get_command` with `{"id": "dev.c…", "wait": 60}` answers when it finishes, or after 60 seconds.
- `get_command` with `{"id": "dev.c…", "since": 4096, "wait": 60}` answers only the output after that byte, as soon as there is some. Every answer has a `nextOffset` to pass as the next `since`. `remainingBytes` means more is ready to read now.
- `get_command` with `{"id": "dev.c…", "stop": true}` stops it and the processes it started, those still running after it ended included.

hatch kills a command and the processes it started after 10 minutes unless `timeout` says otherwise, up to `24h`. A server you start with `&` counts, so give it a longer `timeout`, or start it with `setsid` to have hatch leave it alone.

## Start a server

```json
{"workspace": "dev", "command": "npm run dev", "directory": "work/app", "waitFor": "localhost:\\d+", "timeout": "8h"}
```

The call answers as soon as the output matches `waitFor`, the command ends, or `wait` passes, and `matched` says whether it did. `get_command` and `send_input` take `waitFor` too.

`waitFor` is a [Go regular expression](https://pkg.go.dev/regexp/syntax), matched against the output without its colors. `^` and `$` match at the start and end of each line, and `$` also matches where the output ends for now, so `>>> $` waits for a prompt. A match can span at most 16 KiB. When there is too much output to search before `wait` passes, the answer comes on time with `matched` false, and `warning` says from which `since` to search on. With `separateStderr`, `waitFor` and `since` see stdout only.

## Answer prompts

Set `terminal` for a program that asks questions or reads keys: a REPL, a debugger, an installer. Then type into it with `send_input`:

```json
{"workspace": "dev", "command": "python3 -q", "terminal": true, "waitFor": ">>> $", "timeout": "1h"}
```

```json
{"id": "dev.c…", "input": "sum(range(10))", "enter": true, "waitFor": ">>> $"}
```

`send_input` presses `input`, then `key`, then Enter if `enter` is set. `key` is one of `enter`, `tab`, `escape`, `backspace`, `up`, `down`, `right`, `left`, `ctrl-c`, `ctrl-d` and `ctrl-z`. It answers what the program printed after that, once the output pauses, or matches `waitFor`, or after `wait` seconds: 5 unless you set it, or 45 with `waitFor`. The terminal shows what you type, so `output` starts with it.

A program may print more between your last answer and your typing. Then `earlierBytes` counts what `output` doesn't show, and `get_command` with `earlierOffset` as `since` reads it. To get it in the same answer, pass `since` to `send_input`, with the `nextOffset` of your last answer. `waitFor` still looks only at what is printed after you type.

The terminal has 120 columns and 40 rows. `TERM` is `dumb`, so programs print plain lines. A full-screen program such as `vim` needs SSH. A command on a terminal takes no `stdin` and has no separate stderr.

## Find a command again

`list_commands` with `{"workspace": "dev"}` lists the latest commands, newest first, each with its id, state and exit code.

A running command keeps its workspace awake. It is cut off when the workspace restarts or someone puts it to sleep, and then reads `interrupted`. Its output so far, and the output and exit codes of finished commands, stay on the home volume: wake the workspace and `get_command` answers them. A workspace keeps its latest 50 commands and runs at most 32 at once. Of commands that are over it keeps 256 MiB of output, and drops those that ended first when there is more. The five that ended last stay, however much they printed, so you can search a huge output with a few more commands. Copy the file to keep it longer.

If the workspace's node fails, the record of a command may be lost with it. Its output stays: `list_commands` shows it as `interrupted`, with an unknown command.

## Free a full disk

A command still runs when the home volume is full, so you can find and delete what fills it: `df -h ~`, then `du -xh ~ | sort -h | tail`. hatch then keeps its output in a folder under `/tmp`, which a restart empties, and `warning` says so. That folder uses the node's disk, so a huge output there can get the workspace evicted. If hatch can't write there either, the command runs, and `warning` says its output is lost.

When the disk fills up while a command runs on a terminal, the command goes on, but hatch can't keep what it prints. From then on `warning` says that output is missing. Once there is room again, new output is kept, and every offset you have still works.

## Read and change files

`read_file` answers as much as fits in one answer, about 40 KB. With `line` and `lines` it reads whole lines, and `nextLine` is the `line` that reads on. Without them it reads bytes, and `nextOffset` is the `offset` that reads on. `limit` asks for up to 512 KiB at once, which some clients cut or set aside: Claude Code does with an answer over 50,000 characters. A file that isn't text comes as base64, and `encoding` says so.

`edit_file` replaces text in a file of up to 4 MiB:

```json
{"workspace": "dev", "path": "work/app/main.go", "edits": [{"oldText": "port := 80\n", "newText": "port := 8080\n"}]}
```

Each `oldText` must occur exactly once, unless the edit sets `replaceAll`. Edits apply in order, and all are made or none is. Edits and appends to one file that arrive together take turns, so none is lost. The file keeps its mode, and a link keeps pointing to it. The answer shows the changed lines with their numbers.

`write_file` replaces the whole file, makes missing directories, and keeps an existing file's mode. It takes up to 512 KiB a call; send more with `append`.

## When it refuses

- **"its image is older than hatch's command tools"**: put the workspace to sleep and wake it, so it starts hatch's current image. A pinned image needs `update_workspace` with `image` set to `default`, or a rebuild from the current base image.
- **"it is asleep, so its tasks and commands can't be read"**: wake it with `wake_workspace`, then ask again.
- **"oldText occurs 3 times"** or **"oldText isn't in the file"**: add lines around the text until it occurs once, or read the file again. No edit was made.
- **"another process changed ... during the edit"**: a program in the workspace wrote the file at the same moment. Read it again, then edit what it holds now.
- **"it has no task server"**: the workspace was applied by hand or comes from a warm pool, so hatch has no way in. Use SSH.
