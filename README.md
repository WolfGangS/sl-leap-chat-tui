# sl-leap-chat-tui

A terminal chat client for the Second Life viewer, written in Go with the
[Charm](https://charm.sh) libraries ([Bubble Tea](https://github.com/charmbracelet/bubbletea),
[Bubbles](https://github.com/charmbracelet/bubbles),
[Lip Gloss](https://github.com/charmbracelet/lipgloss)).

It connects to a running viewer through [LEAP](https://github.com/secondlife/leap)
(LLSD Event API Plug-in) and shows the conversations that are open in the
viewer.

> **Status:** **Local Chat** works on any recent viewer. **IMs, group chats
> and conferences** work fully on viewers with the `IMSessions` LEAP API
> (Alchemy builds that include `alimlistener.cpp`; see
> [The IMSessions API](#the-imsessions-api)). On other viewers sl-leap-chat-tui falls
> back to reading them from the viewer's UI, which is experimental; see
> [UI scraping](#ims-groups-and-conferences-without-the-api-experimental).

```
 Ally (Alice Resident) │ Bob Linden ●2
╭────────────────────────────╮╭────────────────────────────────────────────────╮
│ ▌ Local Chat               ││ Local Chat                    ● viewer · imapi │
│ ▾ DIRECT                   ││ ────────────────────────────────────────────── │
│     Carol Starbrook     1  ││ 23:58 Bob Linden hi all                        │
│ ▾ GROUPS                   ││ 23:58 * Ally waves                             │
│     Builders Guild         ││ 23:59 Second Life Teleport completed           │
│                            ││                                                │
│                            ││                                                │
│                            ││                                                │
│                            │╰────────────────────────────────────────────────╯
│                            │╭────────────────────────────────────────────────╮
│ + New chat        Settings ││ › Type a message…                        Send  │
╰────────────────────────────╯╰────────────────────────────────────────────────╯
```

## Features

- Vertical tab list with collapsible groups. Tabs appear and disappear as
  conversations open and close.
- Unread counts on each tab, and a total on each collapsed group
- Chat history that scrolls and wraps long lines. Emotes (`/me`) and
  system/object messages are styled differently.
- **Earlier history:** each conversation shows its last 10 messages of
  history. Scrolling up past the top (`pgup`, `ctrl+u` or the mouse wheel)
  shows 20 more at a time, keeping your place, until the start. The history is
  held in memory, so this is instant. Where it comes from depends on the
  interface: the complete chat logs with `imapi`, what's in the viewer's
  window with `scrape`. Local Chat has none.
- Chat bar at the bottom with a **Send** button, plus a connection indicator
- **New conversations:** `ctrl+n`, or **+ New chat** at the bottom of the tab
  list, opens a list of who you can start a conversation with. Type to filter,
  then `enter` or click to start it; the new conversation is selected.
  With `imapi` it lists friends (online first), groups and nearby people.
  With `scrape` it lists groups and nearby people only: the viewer's People
  window shows friends' names but not their IDs, and it starts an IM on a
  double-click, which LEAP can't send. Group chats start with
  `GroupChat.startGroupChat`. IMs start with `IMSessions.startIM`, or with
  `scrape` through the viewer's `agent/<id>/im` link handler.

## Setup

sl-leap-chat-tui is one program with two roles: the viewer runs it as a
LEAP plugin (`sl-leap-chat-tui bridge`), and you run it in a terminal as the
chat UI. [How it connects](#how-it-connects) explains how they fit together.

It runs on **Linux, macOS and Windows** (Windows 10 version 1803 or
later, which added the Unix domain sockets the bridge and TUI use).

1. Download the archive for your platform from the
   [releases page](https://github.com/WolfGangS/sl-leap-chat-tui/releases)
   and unpack it (Linux and macOS: `.tar.gz`; Windows: `.zip`; check it
   against `SHA256SUMS` if you like). `sl-leap-chat-tui version` prints the
   version. Or build it yourself (or cross-compile with `GOOS`/`GOARCH`, e.g.
   `GOOS=windows GOARCH=amd64 go build -o sl-leap-chat-tui.exe ./cmd/sl-leap-chat-tui`):

   ```sh
   go build -o sl-leap-chat-tui ./cmd/sl-leap-chat-tui        # sl-leap-chat-tui.exe on Windows
   ```

2. Start the viewer with the bridge as a LEAP plugin. Use the full path to
   sl-leap-chat-tui, since the viewer may not have your shell's `PATH` or working
   directory:

   ```sh
   # Linux
   /path/to/viewer/alchemy --leap "$HOME/bin/sl-leap-chat-tui bridge"

   # macOS (the executable inside the app bundle)
   "/Applications/Alchemy.app/Contents/MacOS/Alchemy" --leap "$HOME/bin/sl-leap-chat-tui bridge"
   ```

   ```bat
   rem Windows (Command Prompt)
   "C:\Program Files\Alchemy\AlchemyViewer.exe" --leap "C:/Tools/sl-leap-chat-tui.exe bridge"
   ```

   Executable names depend on the viewer and its release channel (an Alchemy
   test or beta build is named after its channel instead of `AlchemyViewer` /
   `Alchemy`). The viewer splits the `--leap` text on spaces itself, treats `\` as an
   escape character and `"` or `'` as quotes. So on Windows write the path
   with forward slashes (`C:/Tools/sl-leap-chat-tui.exe`) or doubled backslashes, and
   put a path containing spaces in single quotes:
   `--leap "'C:/My Tools/sl-leap-chat-tui.exe' bridge"`. On Windows the bridge closes
   the console window that opens when the viewer starts it, so you may see it
   flash briefly.

   `--leap` is a command-line option only; the viewer doesn't save it, so it
   has to be passed every launch. Put it in a launcher script, `.desktop`
   file or shortcut if you use it a lot. `--leap` can be given more than once
   to run several plugins.

3. Log in, then in a terminal run:

   ```sh
   sl-leap-chat-tui
   ```

   With more than one viewer running, each account gets a tab; see
   [Sockets and picking a viewer](#sockets-and-accounts).

   On Windows use Windows Terminal (or another terminal with ANSI and mouse
   support). The header shows **● viewer** once connected, followed by the
   interface used for IMs: **· imapi** with the
   [IMSessions API](#the-imsessions-api), **· scrape** when reading the viewer
   UI. Local Chat fills in after you log in.

### Sockets and accounts

The bridge opens its socket **only once you're logged in**, since a viewer at
the login screen has nothing to offer the TUI. The socket is named after the
account, in a per-user folder that only your user can use:

| OS | Socket folder | Example |
|---|---|---|
| Linux | `$XDG_RUNTIME_DIR/sl-leap-chat-tui`, or `/tmp/sl-leap-chat-tui-<uid>` | `alice.sock` |
| macOS | `~/Library/Caches/sl-leap-chat-tui` | `bob.linden.sock` |
| Windows | `%LocalAppData%\sl-leap-chat-tui` | `alice.sock` |

Socket paths are limited to about 100 bytes, so a name that would take the
path past that (an unusually long home folder, say) is shortened to fit.
Names follow the viewer's own username rules ("Alice Resident" becomes
`alice`, "Bob Linden" becomes `bob.linden`). A second viewer logged in to the
same account gets `-<pid>` added. The name comes from the best source the
viewer has:

1. `IMSessions.getAgent`, on viewers with the [viewer patch](viewer-patch).
2. The **login screen**, on other viewers such as the official one. While
   nobody is logged in, the bridge reads the username field there twice a
   second with `LLWindow.getInfo`: the saved account you picked, or what you
   typed. `LLAgent.getID` tells it when you've logged in. Only the username
   is read, never the password.
3. The **agent key** from `LLAgent.getID`, shortened to its first 8
   characters (`agent-0f3c1a2b.sock`, shown as "agent 0f3c1a2b" on its tab),
   if no name could be read, for example with command-line logins that skip
   the login screen.
4. `viewer-<pid>.sock` on viewers that can't report logins at all (before
   2025). Their bridge opens the socket straight away.

Run plain `sl-leap-chat-tui` and it connects to **every** bridge in that folder,
showing each logged-in account as a tab across the top:

```
 Ally (Alice Resident) │ Bob Linden ●2
```

Click a tab, or press `ctrl+←` / `ctrl+→`, to switch. Each account keeps its
own conversations, history and unread counts while you look at another; a
tab shows its unread total (`●2`). Viewers that start or quit later gain or
lose their tab within a few seconds. With none running, the TUI waits until
one appears.

`sl-leap-chat-tui -h` prints the folder. To use one particular socket instead, pass
`--socket` on both sides (the TUI then shows just that one):

```sh
alchemy --leap "sl-leap-chat-tui bridge --socket /tmp/alt.sock"
sl-leap-chat-tui --socket /tmp/alt.sock
```

`sl-leap-chat-tui demo` runs the TUI with two fake accounts and no viewer, which is
handy for working on the UI.

## Settings

**Settings** at the bottom of the tab list (or `ctrl+o`) opens the settings
window. It has two lists:

- The **colour scheme**: Pink (the default), Ocean, Forest, Sunset,
  Monochrome, and Light background for terminals with a light background.
  Moving through the list previews each scheme on the whole screen; `enter`
  or a click keeps it, `esc` puts the old one back.
- **Modules**, each with a checkbox. `enter`, `space` or a click turns one on
  or off straight away. A module that stops with an error is unticked, with
  the reason shown under it. See [Modules](#modules).

Settings are saved as JSON in the usual per-user place:

| OS | Settings file |
|---|---|
| Linux | `~/.config/sl-leap-chat-tui/config.json` (or under `$XDG_CONFIG_HOME`) |
| macOS | `~/Library/Application Support/sl-leap-chat-tui/config.json` |
| Windows | `%AppData%\sl-leap-chat-tui\config.json` |

The enabled modules are saved as `"modules": {"chatlog": true}`.

The file is only written when you change something. Keys a newer version
added are kept when an older one saves it. A file that can't be read is
ignored (with a warning) and replaced the next time you save.

### Custom colours

Picking a colour scheme writes **every colour** into the file, so you can edit
them for a custom palette:

```json
{
  "theme": "ocean",
  "colors": {
    "accent": "39",
    "on_accent": "0",
    "dim": "24",
    "text": "153",
    "time": "67",
    "self": "51",
    "system": "103",
    "system_text": "146",
    "online": "50",
    "offline": "167",
    "group": "74",
    "cursor_bg": "236",
    "button_dim": "67",
    "button_bg": "236",
    "jump": "45",
    "authors": ["117", "81", "153", "111", "159", "75", "123", "189"]
  }
}
```

| Key | Used for |
|---|---|
| `accent` | titles, the selected tab, badges, focused borders, the Send button |
| `on_accent` | text drawn on the accent colour |
| `dim` | unfocused borders and hints |
| `text` | conversation names in the tab list |
| `time` | message times |
| `self` | your own name in the chat |
| `system`, `system_text` | "Second Life" and objects, and their messages |
| `online`, `offline` | online/offline marks; `offline` also colours errors |
| `group` | group headers in the tab list |
| `cursor_bg` | the highlighted row |
| `button_dim`, `button_bg` | a disabled button's text and background |
| `jump` | the "↓ Latest" button |
| `authors` | the colours people's names are picked from |

Each colour is a terminal 256-colour code (`"0"`–`"255"`) or a hex colour
(`"#ff8800"` or `"#f80"`). A colour you leave out comes from the scheme named
in `theme`. Invalid values are ignored and listed in the settings window.
A palette that doesn't match a built-in scheme shows there as **Custom (from
file)**, ticked, and stays in use until you pick another scheme.

## Modules

Modules run inside the TUI alongside the chat and react to it. They're off
until you tick them in the settings window.

### Chat log

Writes every message from then on to a log file per account, named after
it (`Alice Resident.log`), in:

| OS | Chat log folder |
|---|---|
| Linux | `~/.local/share/sl-leap-chat-tui` (or under `$XDG_DATA_HOME`) |
| macOS | `~/Library/Application Support/sl-leap-chat-tui/Chat Logs` |
| Windows | `%AppData%\sl-leap-chat-tui\Chat Logs` |

One line per message, saying where it was said:

```
[2026-12-01 18:04:05] [Local] Bob Linden: hi all
[2026-12-01 18:04:09] [IM Carol Starbrook] Carol Starbrook: are you coming?
[2026-12-01 18:04:12] [Group Builders Guild] Finn Holloway waves
```

History loaded when a conversation opens isn't logged (the viewer keeps
its own logs of that), only what arrives while the TUI is running. If the
viewer can't say which account is logged in, the file is named after its
UUID. The demo's accounts log to `… (demo).log`.

### Event log

Writes every [event](#events-and-modules) from all accounts to
`event.log.jsonl`, one JSON object per line, for scripts and debugging:

| OS | Event log |
|---|---|
| Linux | `~/.local/share/sl-leap-chat-tui/event.log.jsonl` (with the chat logs) |
| macOS | `~/Library/Application Support/sl-leap-chat-tui/event.log.jsonl` (with the settings) |
| Windows | `%AppData%\sl-leap-chat-tui\event.log.jsonl` (with the settings) |

Each line is the event as described in [Events and
modules](#events-and-modules), with `"event"` saying which kind it is
(`"message"` for now). The file grows until you delete it.

## Keys

| Where     | Key                     | Action                     |
|-----------|-------------------------|----------------------------|
| anywhere  | `tab` / `shift+tab`     | switch between list and chat bar |
| anywhere  | `pgup` / `pgdn`, `ctrl+u` / `ctrl+d` | scroll chat (up past the top shows earlier history) |
| anywhere  | `ctrl+pgdown`           | jump to the newest message |
| anywhere  | `ctrl+n`                | start a new conversation   |
| anywhere  | `ctrl+←` / `ctrl+→`     | previous / next account tab |
| anywhere  | `ctrl+o`                | settings                   |
| anywhere  | `ctrl+c`                | quit                       |
| tab list  | `↑` `↓` / `k` `j`       | move between tabs          |
| tab list  | `g` / `G`               | jump to top / bottom       |
| tab list  | `enter` / `space`       | collapse or expand a group |
| tab list  | `←` `→` / `h` `l`       | fold / unfold group        |
| tab list  | `i` / `/`               | focus the chat bar         |
| tab list  | `q`                     | quit                       |
| chat bar  | `enter`                 | send                       |
| chat bar  | `esc`                   | back to the tab list       |

### Mouse

- Click a tab to switch to it. The chat bar gets focus so you can type right away.
- Click a group header to collapse or expand it.
- Click a `↑ more` / `↓ more` hint to scroll the tab list.
- Click the chat area or chat bar to focus the chat bar.
- Click **Send** at the end of the chat bar to send, the same as `enter`.
- Click **+ New chat** at the bottom of the tab list to start a conversation,
  then click who with.
- Click an account tab in the top row to switch accounts.
- Click **Settings** at the bottom of the tab list to open the settings, then
  click a colour scheme to use it.
- When you've scrolled up so the newest message is out of view, a **↓ Latest**
  button appears in the top right of the chat (**↓ 3 new** once new messages
  arrive below). Click it, or press `ctrl+pgdown`, to jump back down.
- The mouse wheel scrolls whichever pane the pointer is over.

Because the app uses the mouse, to select text in the terminal you need to
hold `shift` while dragging.

## Checking that it's working

The bridge writes to the viewer's log, with every line prefixed
`LLLeap::rstderr : sl-leap-chat-tui:`. The log is in the viewer's log folder:

| | Alchemy | Official viewer |
|---|---|---|
| Linux | `~/.local/state/alchemynext/Alchemy.log` | `~/.secondlife/logs/SecondLife.log` |
| macOS | `~/Library/Application Support/AlchemyNext/logs/Alchemy.log` | `~/Library/Application Support/SecondLife/logs/SecondLife.log` |
| Windows | `%APPDATA%\AlchemyNext\logs\Alchemy.log` | `%APPDATA%\SecondLife\logs\SecondLife.log` |

To watch it on Linux or macOS (on Windows, open it in an editor that
reloads, or use `Get-Content -Wait` in PowerShell):

```sh
tail -f ~/.local/state/alchemynext/Alchemy.log | grep -E 'LLLeap|sl-leap-chat-tui'
```

A working start looks like:

```
processing --leap "'/path/to/sl-leap-chat-tui bridge'"
LLProcess::launch : Launched sl-leap-chat-tui (PID: 97137)
sl-leap-chat-tui: using localchat
sl-leap-chat-tui: using imapi
sl-leap-chat-tui: logged in as Alice Resident; TUI socket /run/user/1000/sl-leap-chat-tui/alice.sock
sl-leap-chat-tui: TUI connected (3 open conversations)
```

While you're logged in, the bridge's socket exists in the socket folder (see
[Sockets and picking a viewer](#sockets-and-accounts)), and the TUI
header shows **● viewer**. If the bridge stops, the log shows
`LLLeap::done : sl-leap-chat-tui: exited with code ...` with the reason just before
it, and the socket is removed.

A warning that the viewer `Failed to parse LLSD notation for control
'LeapCommand'` is harmless: the viewer tries to read `--leap` as LLSD first,
then uses it as a plain command line.

## Troubleshooting

- **TUI says "waiting for a logged-in viewer"**: no bridge socket exists yet.
  It only appears once you're logged in. Check that the viewer was started
  with `--leap`, and look for `logged in as …; TUI socket …` in the viewer's
  log. That's also where the bridge's errors go.
- **"another sl-leap-chat-tui bridge is already listening"**: another viewer is
  already running the bridge on that socket. Use `--socket` (see above).
- **Running `sl-leap-chat-tui bridge` by hand** refuses to start in a terminal. It only
  works as a child of the viewer.
- **No IMs show up**: look in the viewer log for `using imapi` or
  `using uiscrape`, or for `no provider available (imapi: ...; uiscrape: ...)`
  explaining what the viewer lacks. With `uiscrape`, IMs only appear once
  they're docked in the viewer's Conversations window.

## How it connects

```mermaid
flowchart LR
    subgraph A["Viewer logged in as Alice"]
        va["Second Life viewer<br/>(started with --leap)"]
        ba["sl-leap-chat-tui bridge<br/>(LEAP plugin, a child<br/>process of the viewer)"]
        va <-->|"LEAP over stdin/stdout<br/>(LLSD messages)"| ba
    end
    subgraph B["Viewer logged in as Bob"]
        vb["Second Life viewer<br/>(started with --leap)"]
        bb["sl-leap-chat-tui bridge"]
        vb <-->|"LEAP"| bb
    end
    tui["sl-leap-chat-tui<br/>(TUI in your terminal,<br/>one tab per account)"]
    ba <-->|"Unix socket alice.sock<br/>(JSON lines)"| tui
    bb <-->|"bob.linden.sock"| tui
```

A LEAP plugin is a child process the viewer starts with `--leap "<command>"`.
The viewer talks to it over the plugin's **stdin and stdout**, and copies its
**stderr** into the viewer log. Since stdin/stdout are taken by the protocol,
the plugin can't also draw a UI there. sl-leap-chat-tui is therefore split in two:

- **`sl-leap-chat-tui bridge`**: the plugin the viewer starts. It speaks LEAP to the
  viewer, keeps the open conversations and recent history, and serves them on
  a Unix socket. It exits when the viewer quits.
- **`sl-leap-chat-tui`**: the TUI. Run it in any terminal. It connects to the bridge's
  socket, and reconnects by itself if the viewer restarts. You can quit and
  reopen it at any time without restarting the viewer. A reconnecting TUI gets
  the recent history again.

### Which viewers work

sl-leap-chat-tui isn't specific to Alchemy. Everything it uses comes from Linden Lab's
viewer code, so it should work with the official Second Life viewer and with
third-party viewers based on recent Linden code:

| Feature | Added by Linden Lab | If missing |
|---|---|---|
| `--leap`, `LLChat` pump, `LLChatBar.sendChat` | 2011 | sl-leap-chat-tui can't work |
| Binary LLSD from viewer to plugin | 2022 | older viewers send notation, which is also supported |
| `LLAgent.getID` | 2025 | your own messages are recognised from the echo of what you send |
| `LLWindow.getSubtree`, `pasteText` | 2026 | without `IMSessions` either: no IMs, groups or conferences; Local Chat still works |
| `IMSessions` | Alchemy (`alimlistener.cpp`) | IMs fall back to UI scraping |

The protocol details were checked against Alchemy's copy of the viewer code.
It hasn't been run against the official viewer yet.

### The LEAP protocol, briefly

Each message, in either direction, is `<byte length>:<LLSD>`, where the LLSD is
a map `{pump: <name>, data: <event>}`:

- **viewer → plugin:** binary LLSD (`<? LLSD/Binary ?>` header). Older viewers
  send notation LLSD. Both are supported.
- **plugin → viewer:** notation LLSD. This is the only format the viewer
  accepts from plugins.

The viewer's first message names the plugin's **reply pump** and a **command
pump**. The bridge then asks the command pump to `listen` to `LLChat`, so
every nearby chat line is forwarded to it. Requests that expect an answer carry
`reply` (the reply pump) and a `reqid`, which the viewer echoes back. The code
is in [`internal/leap`](internal/leap) and [`internal/llsd`](internal/llsd).

### Providers

The bridge gets conversations from **providers**, modules in
[`internal/provider`](internal/provider) that each handle one kind of
conversation. The bridge runs them in **slots**. Each slot lists
alternatives in order of preference, and the first one the viewer supports
(its `Probe` succeeds) is used:

| Slot | Providers, in order of preference | Covers |
|---|---|---|
| 1 | `localchat` | Local Chat |
| 2 | `imapi`, then `uiscrape` | IMs, group chats, conferences |

A provider implements `provider.Provider` (`Probe`, `Run`, `Send`). It reports
sessions and messages through `provider.Host`, and talks to the viewer through
`provider.Viewer` (request/reply, posting, subscribing to pumps, checking
whether an API has an operation). Session IDs are prefixed per provider, and
the bridge routes each message you send to the provider that owns its
session. `imapi` is used when the viewer has the `IMSessions` API, and
`uiscrape` otherwise. The slots are set up in `bridgeSlots` in
[`cmd/sl-leap-chat-tui/main.go`](cmd/sl-leap-chat-tui/main.go); the viewer log says which one
is in use (`using imapi` or `using uiscrape`).

### What the viewer exposes

Local Chat uses LEAP APIs every viewer has:

| Purpose | Viewer API | Notes |
|---|---|---|
| Receive nearby chat | `LLChat` event pump (via the command pump's `listen`) | Typing indicators and RLV `@` commands are filtered out |
| Send nearby chat | `LLChatBar` → `sendChat` | The viewer **silently drops** sends less than 1 s apart, so the bridge queues and paces them. `/42 text` sends on channel 42, as in the viewer's chat bar |
| Recognise your own messages | `LLAgent` → `getID` | Optional; see above |

Nearby chat is always open in the viewer, so it's always shown. For other
conversations, the stock LEAP APIs can't list which IM, group or conference
sessions are open, report them opening or closing, or deliver their messages.
`GroupChat` can *send* to a group, but that's all. Hence the `IMSessions`
API, and the `uiscrape` fallback for viewers without it.

### The IMSessions API

`IMSessions` is a small LEAP API added to Alchemy in
`indra/newview/alimlistener.{h,cpp}`, plus two lines in
`indra/newview/CMakeLists.txt`. A copy, with a patch that applies it to an
Alchemy checkout, is in [`viewer-patch/`](viewer-patch). It wraps the viewer's own IM session model
(`LLIMModel`, `LLIMMgr`), so it sees every open IM, group and conference
session with real IDs, whether or not its window is open or docked.

| Operation | Request | Reply |
|---|---|---|
| `getSessions` | | `sessions`: `[{session_id, name, type, other_participant_id}]`, `type` being `im`, `group` or `conference` |
| `getHistory` | `session_id`, optional `count` (default 100) | `messages`: `[{from, from_id, message, time}]`, oldest first. This is what the session holds in memory: messages since it opened, plus the recent log lines the viewer loads with it |
| `getTranscript` | `session_id`, optional `count` (default 1000), `skip` (default 0) | the **complete transcript** from the chat log files (the ordinary log plus Alchemy's monthly shards): `messages`: `[{from, from_id, message, time, datetime}]`, oldest first; `total`, the size of the whole transcript; `more`, true if older messages remain. Pages run backwards from the newest message, so `skip: 1000` fetches the 1000 before the newest 1000. The files are read on a worker thread, so the viewer doesn't stall; the reply comes when they're read. It errors while the viewer's chat history is unavailable (logged out) |
| `sendMessage` | `session_id`, `message` | an error if the session isn't open or is still starting |
| `getFriends` | | `friends`: `[{id, name, online}]` for everyone on the friends list (`name` is empty until the viewer has fetched it) |
| `getAgent` | | the logged-in account: `id`, `username` (e.g. "Alice Resident"), `display_name`; before login the null `id` and empty names |
| `startIM` | `avatar_id` | opens a one-to-one conversation, as the viewer's IM buttons do; `session_id` of the new session, which is also reported as `session_added` |

Events are posted on the `IMSessionEvents` pump (subscribe with the command
pump's `listen`):

| `type` | Fields |
|---|---|
| `session_added`, `session_updated` | `session` |
| `session_removed` | `session_id` |
| `session_id_updated` | `old_session_id`, `new_session_id`, `session` (outgoing conferences get their real ID from the server) |
| `message` | `session_id`, `from`, `from_id`, `message`, `time`; includes your own messages |

When a conversation opens, `imapi` loads its complete transcript with
`getTranscript` and keeps it in memory (a few megabytes even for years of
chat). Transcript lines carry only sender names, so `imapi` first reads the
session's in-memory history, whose messages carry sender IDs, to learn how
your own name appears. Without logs (logging turned off) it uses the
in-memory history instead.

The viewer creates the API on the first request to `IMSessions` (it is a
`LazyEventAPI`), so it costs nothing unless a plugin uses it, and only then
starts posting events. A plugin should therefore `listen` to
`IMSessionEvents` first and then call `getSessions`, which is what `imapi`
does. `sendMessage` sends the way the IM window does (`LLIMModel::sendMessage`).
The API applies no RLVa behaviour of its own.

### IMs, groups and conferences without the API (experimental)

On viewers without `IMSessions`, the `uiscrape` provider takes over.

The `uiscrape` provider reads these from the viewer's own windows using the
`LLWindow` UI-inspection API. It needs `LLWindow.getSubtree`, which Linden Lab
added in 2026; on older viewers it switches itself off and logs why.

**Reading.** Every 1.5 s it fetches the UI tree of the Conversations window.
For each conversation docked there, it reads:

- the **name**, from the window title;
- the **kind**, from the icon beside the input box: an avatar icon means a
  one-to-one IM, a group icon a group chat or conference. Groups are told
  apart from conferences by matching the name against your groups
  (`LLAgent.getGroups`);
- the **chat history text**. New messages are what was added since the last
  poll, split on the `[time] Name: ` prefix the viewer puts before each one.

Conversations appear in sl-leap-chat-tui when they're open in the viewer's
Conversations window and disappear when they're closed. History already in
a window when sl-leap-chat-tui first sees it is loaded as earlier history and
doesn't count as unread.

**Sending.**

- **Group chats** use `GroupChat.sendGroupIM`, a proper API.
- **One-to-one IMs and conferences** have no sending API, so sl-leap-chat-tui operates
  the viewer's UI. It opens the Conversations window if needed and clicks the
  conversation in the list. Then it clicks the input box, pastes the text, and
  reads the box back. **It only presses Enter if the text is in that
  conversation's box**, so a misplaced click can never send the text somewhere
  else (for example into Local Chat). It also refuses if you have an unsent
  draft in that conversation in the viewer.

  This moves the viewer's keyboard focus and the conversation it shows, so
  don't type in the viewer while sending from sl-leap-chat-tui. Start the bridge with
  `--no-ui-send` to turn it off. Group chats keep working.

**Limitations.**

- **Only conversations docked in the Conversations window are followed.** A
  conversation torn off into its own window disappears from sl-leap-chat-tui until it's
  docked again. Finding torn-off windows means fetching the UI tree of every
  open window, which can be hundreds of megabytes (the inventory window alone
  is huge) and stalls the viewer.
- No real session or avatar IDs are visible in the UI, so conversations are
  identified by name. Two open conversations with the same name are shown as
  one.
- Messages are parsed from formatted text. The default and plain-text chat
  styles work. Alchemy's IRC-style layout and unusual timestamp formats may be
  attributed wrongly, in which case lines are shown as notices.
- Your own messages are recognised by your name, which is learned from Local
  Chat or from the first message you send.
- New messages show up after up to 1.5 s. Each poll makes the viewer
  serialize the Conversations window, so very long histories cost some viewer
  performance; the bridge logs a warning if the window gets very large. `--scrape-interval`
  changes the rate, and `--no-scrape` turns IMs off.
- Clicks need the viewer's UI scale, which is taken from the `UIScaleFactor`
  setting. On HiDPI screens the system scale may also apply; if sending says
  it couldn't put the text into the input box, pass `--ui-scale` (for
  example `--ui-scale 2`).

On a viewer with [the IMSessions API](#the-imsessions-api), none of this
applies: `imapi` is used instead.

## Development

Requires Go 1.27 or newer.

```sh
go run ./cmd/sl-leap-chat-tui demo      # UI with fake data
go test ./...                  # tests
```

`internal/bridge` has an end-to-end test where a fake viewer speaks real LEAP
framing to the bridge and a real TUI client connects over the socket.

### Events and modules

The TUI (not the bridge) publishes what happens in its accounts on an event
bus (`internal/events`), so [modules](#modules) can react to it, for
example to forward chat to a Discord or Telegram bot. A module implements
`events.Module` and is listed in `Available()` in `internal/modules`, which
puts a checkbox for it in the settings window.
[`internal/modules/chatlog`](internal/modules/chatlog) is a complete example.
A module runs while it's enabled: `Run` is cancelled when it's turned off
or the TUI quits. It subscribes with `bus.Subscribe(ctx, 0)`:

```go
func (m *Forwarder) Run(ctx context.Context, bus *events.Bus) error {
	sub := bus.Subscribe(ctx, 0)
	for e := range sub.C {
		if msg, ok := e.(events.Message); ok {
			// msg.Type, msg.From, msg.To, msg.Message, ...
		}
	}
	return ctx.Err()
}
```

Publishing never blocks the UI. A subscriber more than its buffer behind
(256 events by default) misses events, which `sub.Dropped()` counts.

Each new message (received, or sent by the account) is an `events.Message`.
History loaded when a conversation opens or the TUI connects doesn't produce
events. As JSON (which is how the [event log](#event-log) writes it):

```json
{
  "event": "message",
  "account": {"id": "/run/user/1000/sl-leap-chat-tui/alice.sock", "uuid": "…", "name": "Alice Resident"},
  "type": "im",
  "session_id": "im:…",
  "from": {"uuid": "…", "name": "Carol Starbrook"},
  "to": {"uuid": "…", "name": "Alice Resident"},
  "message": "hi",
  "time": "2026-12-01T18:04:05+01:00"
}
```

`type` is `local`, `im`, `group` or `conference`. `to` depends on it:

| `type` | `to` |
|---|---|
| `local` | nobody: `uuid` is the null key, `name` is empty |
| `im` | the other person, or the account itself for incoming messages |
| `group` | the group |
| `conference` | the conference session |

`self`, `emote` (the `/me` is removed from `message`) and `system` (from the
viewer, the region or an object) are set when they apply. Some UUIDs can be
empty:

- **uiscrape** doesn't know any session's UUID, so `to` has only a name for
  IMs you send and for groups and conferences, and `from.uuid` is empty in
  IMs, groups and conferences except on the account's own messages.
- The **account's UUID** comes from `LLAgent.getID` (viewers from 2025 on)
  when the TUI connects. Without it, `account.uuid` is empty, and so is the
  UUID of the account in `from` and `to`.

`sl-leap-chat-tui demo` publishes events too, with made-up UUIDs, for
trying out a module without a viewer.

### CI and releases

[`.github/workflows/ci.yml`](.github/workflows/ci.yml) checks formatting,
vets, builds and runs the tests on Linux (with the race detector), macOS and
Windows for every push and pull request. Pushing a version tag such as
`v1.2.3` also publishes a GitHub release, once the tests pass everywhere.
The release has archives for Linux, macOS and Windows on x64 and ARM64,
plus `SHA256SUMS`:

```sh
git tag v1.2.3 && git push origin v1.2.3
```

[`scripts/build-release.sh`](scripts/build-release.sh) builds the same
archives locally: `scripts/build-release.sh v1.2.3 dist`.

Platform-specific code is small: the default socket path
(`internal/ipc/socket_*.go`), socket file handling
(`internal/bridge/socket_*.go`) and closing the console window on Windows
(`cmd/sl-leap-chat-tui/console_*.go`). Everything builds and vets for Linux, macOS and
Windows (`GOOS=darwin go vet ./...`, `GOOS=windows go vet ./...`). The test
suite runs on Linux; under Wine the Windows build passes everything except
the bridge's socket tests, because Wine doesn't implement Unix domain sockets.

The LLSD code can also be checked against the viewer's own C++
implementation. [`tools/llsdcheck`](tools/llsdcheck) builds a small program
against a viewer build tree. It produces binary LLSD the way the viewer sends
it, and parses notation exactly the way the viewer parses plugin output.

```sh
tools/llsdcheck/build.sh ../alchemy-public ../alchemy-public/build-Linux-ninja
SL_LEAP_CHAT_TUI_LLSDCHECK=$PWD/llsdcheck go test ./internal/llsd/
```

### Project layout

```
cmd/sl-leap-chat-tui/       entry point: TUI, bridge and demo subcommands, provider slots
internal/chat/     sessions, messages, and the events backends send to the UI
internal/tui/      Bubble Tea model, sidebar, styles
internal/events/   the TUI's event bus and message events, for modules
internal/modules/  the module list, and starting/stopping enabled modules
  chatlog/         the chat log module
  eventlog/        the event log module (JSON lines)
internal/bridge/   the LEAP plugin: runs providers, serves TUIs on the socket
internal/provider/ provider interfaces (Provider, Host, Viewer) and Identity
  localchat/       Local Chat via LLChat / LLChatBar
  imapi/           IMs, groups, conferences via the viewer's IMSessions API
  uiscrape/        the same via the viewer UI, for viewers without it (experimental)
internal/ipc/      bridge ⇄ TUI protocol (JSON lines over a Unix socket)
internal/leap/     LEAP protocol client (framing, requests, listen)
internal/llsd/     LLSD binary/notation encoding and decoding
internal/dummy/    offline demo backend
internal/settings/ the settings file (per-user config folder)
scripts/           release build script (used by CI)
tools/llsdcheck/   C++ harness for checking LLSD against the viewer
viewer-patch/      the IMSessions viewer API (LGPL, viewer code) and its patch
```

## License

MIT. See [LICENSE](LICENSE). The exception is
[`viewer-patch/`](viewer-patch), which is viewer code and is licensed under the
LGPL 2.1 like the viewer. This matches the
[LEAP](https://github.com/secondlife/leap) reference implementation, and it can
be combined with the LGPL-2.1-licensed Second Life viewer source.
