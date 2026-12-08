# Configuration files

English · [简体中文](../zh-CN/configuration.md)

Finallyshell keeps its hosts and settings in plain JSON files. Passwords
are never written to them; they go to the system's credential store. This
page describes the files. [features.md](features.md) describes the options
behind each setting.

- [Config directory](#config-directory)
- [hosts.json](#hostsjson)
  - [Tunnels](#tunnels)
  - [Proxy](#proxy)
  - [Folders, deleted hosts and other fields](#folders-deleted-hosts-and-other-fields)
  - [Safety](#safety)
- [settings.json](#settingsjson)
- [Sync](#sync)
- [Command history](#command-history)
- [quickcommands.json](#quickcommandsjson)
- [commandeditor.txt](#commandeditortxt)
- [updater.json](#updaterjson)
- [Updates in mygo.json](#updates-in-mygojson)
- [Keys of the key manager](#keys-of-the-key-manager)
- [Where passwords are stored](#where-passwords-are-stored)

## Config directory

All files live in `<user config dir>/finallyshell/`, where the user config
dir is Go's `os.UserConfigDir()`: `~/Library/Application Support` on macOS,
`%APPDATA%` on Windows, and `$XDG_CONFIG_HOME` or `~/.config` on Linux. If
the environment variable `FINALLYSHELL_DIR` is set, that directory is used
instead.

| File | Contents |
|---|---|
| `hosts.json` | Saved hosts and folders (see below). |
| `hosts.v1.json` | The original file, kept when a version 1 `hosts.json` is migrated. |
| `hosts.json.broken-<date-time>` | A copy of a `hosts.json` that could not be read. |
| `settings.json` | The options (see below). |
| `keys.json` | The key manager's keys: names, types, fingerprints, no key material (see [Keys of the key manager](#keys-of-the-key-manager)). Not synced. |
| `known_hosts` | Host keys you have trusted. |
| `mcp-allowed.json` | The coding agents allowed to run commands without asking until revoked (Options › MCP), by their MCP client name, with when. This computer's own: not synced. |
| `agent-activity.json` | What coding agents did on each host (the Agents tab, `get_activity`): the last 100 entries per host, 90 days at most, with the end of each command's output. Synced without the output, in `finallyshell-activity.json` beside the sync file, unless Options › Sync leaves it out. |
| `agent.sock` | The socket coding agents reach the app on, while Options › MCP allows them (see [MCP](features.md#mcp)). Removed when the app quits. |
| `background-<time>.<extension>` | The copy of the terminal background image. |
| `icon-themes/` | File icon themes installed from VSIX files, as `<publisher>.<name>.vsix`. |
| `sync-state.json` | What the last sync synced (see [Sync](#sync)). |
| `hosts.before-sync.json` | `hosts.json` as it was before the last sync that changed it. |
| `history/<host ID>.txt` | The command bar's history of each host, and `history/local.txt` of local terminals (see [Command history](#command-history)). |
| `quickcommands.json` | The Commands tab's quick commands (see [quickcommands.json](#quickcommandsjson)). |
| `quickcommands.json.broken-<date-time>` | A copy of a `quickcommands.json` that could not be read. |
| `commandeditor.txt` | The text of the Commands tab's command editor (see [commandeditor.txt](#commandeditortxt)). |
| `geo/` | IP location data, downloaded only when you agree: `ip2region_v4.xdb`, `ip2region_v6.xdb`, and `cache.json`, the online lookups' answers (see [IP locations](features.md#ip-locations)). |

`mygo dev`, `go run` and the installed app all use the same directory, so
they share hosts and settings.

Files the editor downloads to open with the default app go to the cache
directory instead: `<cache dir>/finallyshell/opened/<time>/`. Folders older
than a day are deleted the next time a file is opened this way.

## hosts.json

Since version 2, `hosts.json` is an object. Version 1 was an array of
hosts. A version 1 file is migrated automatically the first time it is
read: the original is kept as `hosts.v1.json`, and the next save writes
version 2.

```json
{
  "version": 2,
  "folders": [{"id": "f1", "name": "Production"}, {"id": "f2", "name": "Databases", "parent": "f1"}],
  "hosts": [{
    "id": "h1", "name": "web", "addr": "203.0.113.10", "port": 2222, "user": "root",
    "auth": "key", "keyPath": "~/.ssh/id_ed25519",
    "folder": "f2", "notes": "notes", "noMonitor": true,
    "termType": "vt220", "backspace": "ctrl-h", "noRememberPassword": true,
    "loginCommandId": "c1",
    "monitorIfaces": ["eth0", "wg0"],
    "proxy": {"kind": "jump", "jumpHost": "h2"},
    "tunnels": [
      {"kind": "local", "listenPort": 15432, "targetHost": "db.internal", "targetPort": 5432},
      {"kind": "remote", "listenHost": "0.0.0.0", "listenPort": 8080, "targetHost": "127.0.0.1", "targetPort": 3000, "disabled": true},
      {"kind": "dynamic", "listenPort": 1080}
    ],
    "lastConnectedAt": "2026-11-07T10:00:00+08:00",
    "createdAt": "2026-10-01T09:00:00+08:00"
  }, {
    "id": "h2", "name": "bastion", "addr": "198.51.100.1", "user": "jump", "auth": "password",
    "proxy": {"kind": "socks5", "addr": "127.0.0.1", "port": 1080, "user": "alice"}
  }]
}
```

### Tunnels

`tunnels` are the host's port forwards:

- `kind` is `local` (`-L`), `remote` (`-R`) or `dynamic` (`-D`, which has
  no `targetHost` or `targetPort`).
- Without `listenHost`, the tunnel listens on `127.0.0.1` only.
- With `disabled` set to `true`, the tunnel does not start with the
  session.
- Unknown fields in a tunnel are kept as they are.

The listen address of a remote tunnel must be an IP address or
`localhost`; see [Tunnels](features.md#tunnels-page).

### Proxy

`proxy` says how the host is reached:

- `kind` is `socks5` or `http`, which have `addr` and `port`, and `user`
  when the proxy needs authentication;
- or `kind` is `jump`, and `jumpHost` is the ID of the jump host.

Without `proxy`, the host is connected directly. Proxy passwords are not
written to the file either; like host passwords, they are kept in the
credential store (see [Where passwords are stored](#where-passwords-are-stored)).

### Folders, deleted hosts and other fields

- `auth` is how the host logs in: `password`, `key` (with the private key
  file in `keyPath`, or a key of the key manager in `keyId` and
  `keyFingerprint`, see [Keys of the key manager](#keys-of-the-key-manager))
  or `agent`, the keys of the SSH agent at `sshAgent`
  in [settings.json](#settingsjson), with no password or passphrase
  stored. Versions before SSH agent support read `agent` as `password`:
  a host synced to such a version asks for a password there, and saving it
  there makes it a password host.
- `folder` is the ID of the folder the host is in; empty means the top
  level. Folders nest through `parent`.
- A host with `deletedAt` (the time it was deleted) is deleted. It is
  listed only when "Show deleted" is checked in the connection manager.
- `createdAt` is when the host was added. Quick connect sorts the hosts that
  were never connected by it. Hosts saved by older versions do not have it.
- `lastConnectedAt` is when the host last connected, used for the "Recent"
  list of quick connect.

Fields with empty values are not written. Missing fields mean:

| Field | Missing means | Set means |
|---|---|---|
| `noMonitor` | The server monitor is on. | `true`: no monitor, and no extra exec channel. |
| `monitorIfaces` | The network graph shows the busiest interface. | A list of interface names, such as `["eth0", "wg0"]`: the graph shows their sum. Names the server does not have are skipped, and with none left the graph shows the busiest. |
| `termType` | `xterm-256color` | The `TERM` sent to the server. |
| `backspace` | The global setting (`termBackspace`). | `del`: Backspace sends `^?`; `ctrl-h`: it sends `^H`. |
| `delete` | The global setting (`termDelete`). | `vt220`: Delete sends `ESC [3~`; `del`: `^?`; `ctrl-h`: `^H`. |
| `encoding` | The global setting (`termEncoding`). | `utf-8`, `gbk`, `gb18030`, `big5`, `shift_jis`, `euc-jp`, `euc-kr`, `iso-8859-1` or `windows-1252`; unknown values mean UTF-8. |
| `loginCommandId` | No login command is sent. | ID of a saved [quick command](#quickcommandsjson). If the command is missing locally, the host keeps the ID and sends nothing. |
| `noRememberPassword` | Passwords are remembered. | `true`: "Remember password" was turned off. |

### Safety

- Unknown fields (written by a newer version) are kept as they are, and are
  not lost on save.
- Writes go to a temporary file first, which is then renamed, so a half
  written file is never left behind.
- If `hosts.json` cannot be read (for example after a bad hand edit), the
  app first copies it as is to `hosts.json.broken-<YYYYMMDD-HHMMSS>` in the
  same folder, then starts with an empty list. The next save therefore
  cannot destroy the original content.

## settings.json

Every option is saved here as soon as it changes. Keys are written only
when they differ from the default, so a missing key always means the
default.

| Key | Meaning | Default (when missing) |
|---|---|---|
| `language` | UI language: `en` or `zh-Hans`. | Follow the system. |
| `appearance` | `light` or `dark` forces the app's appearance; `system` follows the system's. | Follow the system (also for unknown values). |
| `noAutoSelectTab` | `true` opens new sessions in the background. | New sessions are selected. |
| `minimizeToTray` | `true` hides the main window to the tray when it is closed. | Closing quits. |
| `noConfirmClose` | `true` closes and quits without asking while sessions are open. | Ask first. |
| `confirmCloseSession` | `true` asks before closing a connected or connecting SSH session. | `false` |
| `keepAliveSeconds` | Seconds between the SSH keepalives of each connection, 1 to 3600 (higher reads as 3600); `-1` (any negative number) turns them off, which the options show as 0. Applies to new connections. | 30 (also for `0`) |
| `sshAgent` | The SSH agent of the hosts with `"auth": "agent"`: a Unix socket's path (`~` for the home folder), such as `~/.bitwarden-ssh-agent.sock`, or on Windows a named pipe, `\\.\pipe\<name>`. This computer's own: not synced. Applies to new connections. | `SSH_AUTH_SOCK`; `\\.\pipe\openssh-ssh-agent` on Windows. |
| `downloadDir` | Folder downloads go into. | The system's Downloads folder. |
| `askDownloadDir` | `true` asks where to save each download. | Use `downloadDir`. |
| `copyOnSelect` | `true` copies the mouse selection to the clipboard. | Off. |
| `rightClick` | `paste`, `copy`, `copy-or-paste` or `ignore`. | The context menu (also for unknown values). |
| `noLinkClick` | `true` keeps Ctrl+click (Cmd+click) from opening links. | Links open. |
| `wheelLines` | Lines per mouse wheel notch, 1 to 20 (higher reads as 20). | 3 |
| `shortcuts` | Changed shortcuts only, such as `{"find": "Ctrl+Alt+F", "closeTab": "none"}`. | Platform defaults. |
| `termEncoding` | The server's character encoding for hosts set to "Default": `gbk`, `gb18030`, `big5`, `shift_jis`, `euc-jp`, `euc-kr`, `iso-8859-1` or `windows-1252`. | `utf-8`, no conversion (also for unknown values). |
| `termBackspace` | `ctrl-h`: Backspace sends `^H`, for hosts set to "Default". | `^?` |
| `termDelete` | `del` or `ctrl-h`: what Delete sends, for hosts set to "Default". | `ESC [3~` |
| `localShell` | The program a local terminal runs, with its arguments, as a command line split into words as a shell would (quotes allowed), such as `pwsh -NoLogo` or `/opt/homebrew/bin/fish -l`. This computer's own: not synced. | The login shell; PowerShell on Windows. |
| `optionAsAlt` | `true` makes Option the Alt (Meta) key on macOS. | Off. |
| `termFontFamily` | Terminal font, a comma-separated list. | JetBrains Mono, Cascadia Mono, Consolas, Menlo, DejaVu Sans Mono, monospace |
| `termFontSize` | Font size, 6 to 48. | 13.5 |
| `termLineHeight` | Line height as a multiple of the font's, 0.8 to 2. | 1 |
| `termFontWeight` | Font weight: 300, 400, 500, 600 or 700. | 400 |
| `termNoLigatures` | `true` turns ligatures off. | Ligatures on. |
| `termTheme` | Ghostty color scheme name when following appearance is off. | Tomorrow Night |
| `termFollowAppearance` | `true` switches terminal colors with the window's light or dark appearance. | Off. |
| `termLightTheme` | Ghostty scheme for light windows when following appearance is on. | Tomorrow |
| `termDarkTheme` | Ghostty scheme for dark windows when following appearance is on. | Tomorrow Night |
| `termBackground` | File name of the background image copy. | No image. |
| `termBackgroundFit` | `contain` or `tile`. | Cover. |
| `termBackgroundOpacity` | Image opacity in percent, 5 to 100. | 30 |
| `keepManagerOpen` | `true` keeps the connection manager open after connecting. | It closes. |
| `fileIconTheme` | `minimal`, `bundled:seti`, or `<publisher>.<name>/<theme ID>`. | Material Icon Theme |
| `sftpMenuOrder` | Order of action IDs and `-` separators in the SFTP file list and folder tree context menus. | built-in order |
| `sftpMenuHidden` | Action IDs hidden from both SFTP context menus. | none |
| `sftpQuickDelete` | Show Fast Delete (rm) in the file panel's context menus. Stays on this device. | off |
| `noConfirmSftpQuickDelete` | Start Fast Delete immediately when choosing its menu item. Stays on this device. | off (ask first) |
| `filePathBreadcrumbs` | `true` shows breadcrumb navigation in the file panel's path bar. | Path input. |
| `noFollowTerminalDir` | `true` keeps the file panel where it is when the shell's folder changes. | It follows. |
| `noAgentIcons` | `true` hides the logo of the coding agent running in a session tab, and stops reading the program in the shell's foreground for it. | Shown. |
| `noCommandBar` | `true` hides the command bar under the terminal, and all it does. | Shown. |
| `noCommandBarPaths` | `true` turns the command bar's path picker off. | On. |
| `noCommandBarHistory` | `true` turns the history picker off, and keeping the commands sent. | On. |
| `noCommandBarCommands` | `true` turns command completion off. | On. |
| `noServerHistory` | `true` keeps the server's `~/.bash_history` and `~/.zsh_history` out of the history picker. | Read. |
| `geoLocations` | `on` shows where IP addresses are, from the downloaded ip2region data; `off` hides it (also "Don't Ask Again"). | Not asked yet: the Network tab asks. |
| `geoLocationsV6` | The same for the IPv6 data. | Asked the first time an IPv6 peer shows. |
| `geoOnline` | `true` looks up online (ip-api.com) the addresses the data has no city or ISP for. | Off. |
| `mcp` | `true` lets coding agents use the saved connections through the app's MCP server (Options › MCP). This computer's own: not synced. | Off. |
| `sidebarWidth`, `treeWidth` | Widths of the left column and the file panel's folder tree, as last dragged. | The app's defaults. |
| `monitorPercent`, `terminalPercent` | The share of the left column's height its top place takes (the server monitor's, by default), and the terminal's share above the place under it, in percent. | The app's defaults. |
| `monitorHidden` | The parts of the server monitor hidden from its context menu, for every host: any of `uptime`, `cpu`, `processes`, `network`, `latency`, `disks`, such as `["processes", "disks"]`. A part added in a later version shows until hidden. | Every part shows. |
| `procListPercent`, `procFieldsPercent` | In the Processes tab, the process list's share above the details, and the details' fields' share beside the environment variables, in percent. | The app's defaults. |
| `netListPercent` | In the Network tab, the table's share above the connections and trace tabs, in percent. | The app's defaults. |
| `bottomPanelHidden` | `true` collapses the bottom panel under the terminal to its row of tabs, or, on the right, hides its column. | Open. |
| `monitorSlot`, `sessionListSlot`, `bottomPanelSlot` | Where the server monitor, the session list and the bottom panel are (the Layout page of the options): `leftTop`, `leftBottom`, `rightTop`, `rightBottom` or `underTerminal`. The monitor and the session list take any but `underTerminal`; the panel takes `underTerminal`, `rightTop` or `rightBottom`. Two blocks in one place, a block in a place it may not take, or one of the three missing, reads as the default. | The monitor `leftTop`, the session list `leftBottom`, the panel `underTerminal`; a file without the three reads `bottomPanelSide` and `monitorSide` instead. |
| `bottomPanelSide` | Replaced by `bottomPanelSlot`, read only from a file without the slots: `right` puts the bottom panel at the bottom of the right column. Still written beside the slots (`right` while the panel is in the right column), for older versions of the app. | `""`, under the terminal. |
| `rightPanelWidth` | Width of the column on the terminal's right, in DIPs, as last dragged, whichever blocks are in it: at least 410 while the panel is there, 180 otherwise. | The app's default (460). |
| `monitorSide` | Replaced by `monitorSlot`, read only from a file without the slots: `right` puts the server monitor at the top of the right column. Still written beside the slots (`right` while the monitor is in the right column), for older versions of the app, which show the session list in the left column wherever it is. | `""`, at the top left. |
| `rightMonitorPercent` | The share of the right column's height its top place takes, when both its places are taken, in percent. | The app's default (45). |
| `commandEditorShown` | `true` shows the command editor in the Commands tab. | Hidden. |
| `commandEditorWidth` | The command editor's width beside the command buttons, in DIPs, as last dragged. | The app's default (460). |
| `commandEditorPercent` | The command buttons' share of the Commands tab's height above the command editor, where the tab is too narrow to have it beside them, in percent. | The app's default (40). |
| `commandEditorNoEnter` | `true` turns off the command editor's "Press Enter after each line": the last line it sends goes without a carriage return. | Every line runs. |
| `commandEditorClear` | `true` turns on the command editor's "Clear after sending". | Off. |
| `leftPanelPage` | `connections` shows the Connections page in the bottom-left panel. | The session tabs. |
| `connectionTreeExpanded` | IDs of the folders open on the Connections page, such as `["f1730000000000000000"]`; `[]` for none. By ID, so a renamed or moved folder stays open. | Every folder open. |
| `sync` | The Sync page's settings (see [Sync](#sync)). | Sync is off. |

Details of each option are in [features.md](features.md): see
[General](features.md#general), [Transfers](features.md#transfers),
[Terminal](features.md#terminal-defaults),
[Terminal › Mouse](features.md#terminal--mouse),
[Terminal › Shortcuts](features.md#terminal--shortcuts),
[Terminal › Command bar](features.md#terminal--command-bar),
[Network monitor](features.md#network-monitor),
[Appearance](features.md#appearance-font-color-scheme-background-image),
[File icon themes](features.md#file-icon-themes),
[Connection manager](features.md#connection-manager),
[Connections page](features.md#connections-page),
[Command editor](features.md#command-editor) and
[Layout and split dividers](features.md#layout-and-split-dividers).

## Sync

The Sync page of the options (see [Sync](features.md#sync)) is the `sync`
object of `settings.json`, missing while sync has never been set up:

| Key | Meaning | Default (when missing) |
|---|---|---|
| `provider` | `gist`, `webdav` or `s3`. | Sync is off. |
| `gistId` | The gist holding the file, found or created by the first sync. | Find or create one. |
| `webdavUrl`, `webdavUser` | The WebDAV folder and user. | None. |
| `s3Endpoint`, `s3Region`, `s3Bucket`, `s3Key`, `s3AccessKeyId` | The S3-compatible bucket, the file's key in it and the access key's ID. | Region `us-east-1`, key `finallyshell-sync.json`. |
| `passwords` | `true` includes saved passwords. | Not included. |
| `noActivity` | `true` leaves the coding agents' activity log out of the sync. | Included. |
| `auto` | `true` syncs automatically. | Off. |
| `interval` | Minutes between automatic syncs: 5, 15, 30 or 60. | 15 |

Each settings key is either synced or kept on each computer; the lists are
`syncedSettings` and `localSettings` in `internal/config/sync.go`. Kept
local: `sidebarWidth`, `monitorPercent`, `terminalPercent`, `treeWidth`,
`procListPercent`, `procFieldsPercent`, `netListPercent`,
`monitorHidden`, `bottomPanelHidden`, `bottomPanelSide`, `rightPanelWidth`,
`monitorSide`, `rightMonitorPercent`, `monitorSlot`, `sessionListSlot`,
`bottomPanelSlot`, `commandEditorShown`,
`commandEditorWidth`, `commandEditorPercent`, `commandEditorNoEnter`,
`commandEditorClear`, `termBackground`, `localShell`, `sshAgent`, `downloadDir`,
`askDownloadDir`, `sftpQuickDelete`, `noConfirmSftpQuickDelete`,
`sftpMenuOrder`, `sftpMenuHidden`, `sync`,
`geoLocations`, `geoLocationsV6`, `geoOnline`, `mcp`, `leftPanelPage` and
`connectionTreeExpanded` (the left panel's page and the folders open are
where this computer's window was left, as the pane sizes are), and a
`fileIconTheme` installed from a VSIX or found in an editor's extensions.

Two more files belong to sync, next to `hosts.json`:

- `sync-state.json`: where the last sync synced (`remote`), when (`at`),
  the computer that wrote the file it read (`device`), and the file as it
  was after that sync (`base`), still encrypted with the sync password: the
  next sync compares both sides with it; and whether that sync included
  this computer's saved passwords (`secrets`): when it did not, the next
  sync does not compare passwords with the base, so turning "Include
  saved passwords" on later receives the passwords rather than deleting
  them. Deleting the file makes the next sync keep what either side has,
  as a first sync does.
- `hosts.before-sync.json`: `hosts.json` as it was before the last sync
  that changed it.

The file on the service, `finallyshell-sync.json`, is JSON:
`{"app": "finallyshell", "format": 1, "kdf": "argon2id", "salt": ..., "t": 3, "m": 65536, "p": 4, "cipher": "aes-256-gcm", "nonce": ..., "data": ...}`,
the binary fields in base64. Decrypted, `data` is
`{"schema": 1, "device": ..., "updatedAt": ..., "folders": [...], "hosts": [...], "settings": {...}, "secrets": {...}}`,
where folders and hosts are those of `hosts.json`, settings the synced
keys of `settings.json`, and secrets the saved passwords by their key in
the credential store.

## Command history

The [command bar](features.md#command-bar) keeps the commands sent from
it in `history/<host ID>.txt`, a file per host named by the host's `id`
in `hosts.json`: plain UTF-8 text, one command per line, the oldest first,
each command once (one sent again moves to the end). There is no limit on
the number of commands; once a file passes 10 MB, the oldest are dropped.
Blank commands, and those with a control character other than tab (a
second line, an escape sequence), are not kept, nor read from a file.
A host's file is deleted with the host (when it is deleted for good, not when it goes to
"Show deleted"), and Options › Terminal › Command bar › "Clear history of
all hosts…" deletes the folder. You can edit or delete the files while
the app is closed; one is read the first time the history picker needs
it in a run. [Local terminals](features.md#local-terminal) share one
history, `history/local.txt`, which no host's ID can name.

Sync does not carry the history yet; the format is kept this simple so
that it could.

## quickcommands.json

The [Commands tab](features.md#commands-tab)'s quick commands, the same
for every host:

```json
{
  "version": 1,
  "groups": [{"id": "g1", "name": "Common"}],
  "commands": [
    {"id": "c1", "group": "g1", "name": "Update system", "text": "apt update\napt -y upgrade", "enter": true},
    {"id": "c2", "name": "", "text": "tail -f /var/log/syslog", "enter": false}
  ]
}
```

- `groups` and `commands` are in the order the tab shows them. A
  command's `group` is a group's `id`; a command without one, or whose
  group is gone, is in no group and shows under "All" only.
- `name` is the button's text; an empty one shows the first line of
  `text`. `text` is the command, its lines separated by `\n`; empty
  lines at its end are not sent.
- `enter` sends a carriage return after each line; `false` leaves it off
  after the last line. A command without the key has it on.
- Keys the app does not know are kept as they are when it saves, and a
  newer `version` too.

The file is written as it changes, through a temporary file renamed over
it. If it cannot be parsed, the app copies it as is to
`quickcommands.json.broken-<YYYYMMDD-HHMMSS>` first, shows the tab empty
with a note naming the copy, and the next change replaces the file. If it
cannot be read at all (or the copy fails), the tab says so and nothing
is saved to it until the app starts again.

## commandeditor.txt

The text of the Commands tab's
[command editor](features.md#command-editor), as typed, in UTF-8 with
`\n` line ends: the same for every session, and not synced. It is
written a second after typing stops, and as the app quits, through a
temporary file renamed over it; missing, the editor starts empty. If it
cannot be read, the editor says so and nothing is saved to it until the
app starts again.

## updater.json

The choices of the update window (see [Updates](features.md#updates)) are
kept by MyGo's updater plugin in `updater.json`, in the app's user data
folder rather than the config directory above: `~/Library/Application
Support/Finallyshell` on macOS (on its default file system, which ignores
case, the same folder as the config directory), `%APPDATA%\Finallyshell` on Windows,
and `$XDG_CONFIG_HOME/Finallyshell` or `~/.config/Finallyshell` on Linux.
`FINALLYSHELL_DIR` does not move it.

| Key | Meaning | Default (when missing) |
|---|---|---|
| `automaticChecks` | `false` turns the checks in the background off ("Check for updates automatically"). | On. |
| `automaticDownloads` | `true` installs the updates the background checks find without asking; they run at the next launch. | Ask. |
| `skippedVersion` | The version the user skipped; the background checks do not offer it. | None. |
| `lastCheck` | When the last check succeeded. | Never. |

A damaged file is ignored, as if it were missing.

## Updates in mygo.json

`updates` in `mygo.json` is built into the app: where it reads updates and
the key they must be signed with.

```json
"updates": {
  "publicKey": "bzulz1VGPExGmSlbxgiwEMnQBo89qFOQJTzu/1NsI0g=",
  "github": "twelvejie/finallyshell"
}
```

- `publicKey` is the public half of the key that signs updates. Installed
  copies accept only updates signed with its secret half, which is the
  repository secret `MYGO_UPDATER_PRIVATE_KEY` and never in the
  repository (see [Signing updates](development.md#signing-updates)).
- `github` is the repository whose latest release the app reads the
  update manifests from.

## Keys of the key manager

The keys of the [key manager](features.md#key-manager) are in two places,
both on this computer only: neither is in `hosts.json` or in the sync
payload, and "Include saved passwords" does not include them.

`keys.json`, in the config directory, lists them, with nothing secret:

```json
{
  "version": 1,
  "keys": [{
    "id": "k5f0c2a9e41b7d388", "name": "prod-deploy", "type": "ED25519", "bits": 256,
    "fingerprint": "SHA256:q3VfZt…", "encrypted": true, "createdAt": "2026-12-01T09:00:00+08:00"
  }]
}
```

`id` is random, `type` is `RSA`, `ECDSA`, `ED25519` or `DSA`, `bits` the
length (missing when not known), `fingerprint` the SHA256 fingerprint of
the public key, and `encrypted` says the key has a passphrase.

The key file's content and its passphrase are in the credential store
(see [Where passwords are stored](#where-passwords-are-stored)). MyGo
keeps at most 2,560 bytes in an entry on every system (`mygo.MaxSecretSize`,
what Windows' Credential Manager allows; the Keychain and the Secret
Service take more, but MyGo refuses more everywhere), less than an RSA
4096 key in PEM, so a key is split over several entries:

- `sshkey/<key ID>/<generation>/<n>`, n from 0: the parts, at most 2,048
  bytes each, of `{"key": <the file, base64>, "passphrase": "…"}`;
- `sshkey/<key ID>`: written last, `v1 <generation> <parts> <SHA-256 of
  the whole, hex>`.

A key is used only when its last entry is there and every part matches
its checksum: a write that stopped half way is never used, and the app
deletes the parts it wrote. Replacing a key's content (Edit) writes the
parts of a new generation, then the last entry, then deletes the old
parts, so a failure keeps the old key. Deleting deletes the last entry
first, then the parts. An RSA 4096 key takes three parts.

A host that uses a key has `keyId`, the key's `id`, and
`keyFingerprint`, its fingerprint, in `hosts.json`, and no `keyPath`. On
another computer, as after a sync, the key has another ID: the host then
uses the key with the same fingerprint, and says the key is missing
until there is one. Versions without the key manager keep both fields,
as they keep every field they do not know, and see such a host as a key
host without a key file.

## Where passwords are stored

Passwords and private key passphrases are stored with MyGo's
`mygo.Secrets` in the system's credential store, which the system encrypts
for the current user. The service name is `finallyshell`, not the app's
identifier, so that `mygo dev`, `go run` and the installed app share the
same entries, as they share `hosts.json`. The keys are:

- `host/<host ID>/password`: the password;
- `host/<host ID>/passphrase`: the private key passphrase;
- `host/<host ID>/proxy-password`: the password of this host's SOCKS5 or
  HTTP proxy;
- `sshkey/<key ID>` and `sshkey/<key ID>/…`: a key of the key manager
  with its passphrase (see [Keys of the key manager](#keys-of-the-key-manager));
- `sync/password`: the sync password (see [Sync](features.md#sync));
- `sync/<service>/credential`: the token, password or secret access key of
  the sync service (`gist`, `webdav` or `s3`).

"Remember password" is a per-host setting and covers all of these for the
host.

| System | Where | How to look at it |
|---|---|---|
| macOS | A generic password in the login keychain, with the name (service) `finallyshell` and the key as the account | Keychain Access |
| Windows | A generic credential in Credential Manager, with the target `finallyshell/<key>` | Control Panel → Credential Manager → Windows Credentials |
| Linux | Secret Service (GNOME Keyring, KWallet, KeePassXC and others, through libsecret), with the attribute `service` set to `finallyshell` and `account` set to the key | "Passwords and Keys" (Seahorse), or `secret-tool lookup service finallyshell account host/<host ID>/password` |

How passwords are used:

- When connecting, the app first uses a password already known in this run.
  If there is none, it reads the credential store once, and only if the
  store has none either does it show a password prompt. The same goes for
  every password along the way: the host's, its proxy's, each jump host's,
  and each jump host's proxy's. The password prompt also has "Remember
  password". The host's own private key passphrase is read when
  connecting; if it cannot be read, the key is used as if it had no
  passphrase.
- When the server rejects a saved password, the session shows
  "Authentication failed" and a password prompt opens. When a private key
  is missing its passphrase or the passphrase is wrong, a passphrase prompt
  opens the same way (with "Remember passphrase"). When a jump host rejects
  its password, or a proxy rejects authentication, that hop's password
  prompt opens. After you enter it, the same session reconnects.
- Clicking OK in the connection editor saves to the credential store at
  once, since the user explicitly saved. A password typed into a prompt is
  kept only in memory at first, and saved after a successful login,
  replacing the old one. A wrong password is never saved, and the
  previously saved one stays until one that logs in replaces it.
- Other errors from the credential store (for example the user denying
  access or cancelling an unlock) are treated as "nothing saved". Each
  distinct error is logged only once.
- Turning off "Remember password" deletes the password from the credential
  store and keeps it only in memory, so it must be entered again after the
  app restarts. The choice is saved per host (`noRememberPassword` in
  `hosts.json`), and later password prompts are unchecked by default too.
- When the system has no credential store (on Linux without libsecret,
  without a session D-Bus, or with no Secret Service on D-Bus, which is
  common on servers and minimal desktops), passwords are kept in memory
  only. "Remember password" in the editor and the prompts is disabled, with
  the reason shown below it.
- Reading or writing the credential store may make the system ask the user
  something: to unlock the keychain or keyring, or, on macOS, whether a
  rebuilt app may read an entry saved earlier, the first time it does. These
  calls can take a long time, so the app never makes them on the UI thread
  (see the comment at the top of `internal/app/secrets.go`). They run in
  order on a background goroutine, and the results go back to the UI thread
  through `App.post`.
