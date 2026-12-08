# Changelog

Each version's notes, newest first, in English and Simplified Chinese. A release's notes on GitHub and in the app's update window are its section here; see [Releasing](docs/en/development.md#releasing).

## 0.7.0

### English

- This version brings in the official Finallyshell 0.6.0, which TooonyChen released after this fork's 0.6.0, with its own version number. Everything below up to the MCP item is upstream's: this fork never released them on their own.
- Folders of many small files upload and download far faster: up to 64 of a folder's files go at once, and a small file takes three round trips. Over a link with a 30 ms round trip, 2,000 small files take about 3 seconds each way instead of minutes. Copying remote files to the clipboard is as fast. A downloaded folder now includes its empty folders.
- Open sessions in more than one window: "Move to new window" and "Move to window" in a session row's menu, "Open in new window" in a saved connection's menu, or drag a session's row out of the window to make a new one, or onto another window to move it there. Each window has its own session list.
- Key manager: the "Keys" button in the connection manager imports a private key once, with its passphrase, into the system's credential store. Connections then choose the key by name, and the key file is no longer needed.
- Arrange the main window on the new Options › General › Layout page: put the server monitor, the session list and the bottom panel at the top or bottom of the left or right column, or under the terminal, by dragging them in a thumbnail or choosing a preset.
- Terminal colors can follow the window's appearance: "Follow interface appearance" in Options › Terminal › Color scheme, with one scheme for light and one for dark. It is off by default.
- Login command: in the connection editor's Advanced section, choose a saved quick command to run in the first terminal after each login.
- Copy remote files to the system clipboard: select files or folders in the file table and choose Copy, or press Ctrl+C (Cmd+C on macOS), then paste them in your file manager once the copy has finished.
- Upload from the clipboard: copy files or folders in your file manager, then choose Paste in the file table's context menu or press Ctrl+V (Cmd+V on macOS).
- Move files and folders on the server by dragging them onto a folder in the file table or the folder tree.
- Customize the file panel's context menus in Options › File manager › Context menus: reorder, show or hide the actions and separators of the file list's and the folder tree's menus, with Restore defaults.
- Optional breadcrumbs in the file panel's path bar: Options › File manager › Path bar style. Click a folder of the path to go there; the pencil opens a field to type or paste a path.
- Optional "Fast Delete (rm)" in Options › File manager: the Delete menu then offers Regular Delete and Fast Delete (rm), which removes many files and folders quickly by running `rm` on the server. It asks first unless "Confirm before fast deletion" is unchecked.
- The session list header's button now opens the connection manager; a local terminal still opens from the start page.
- The server monitor shows the real memory usage on old kernels (CentOS 6), where it always showed 100%.
- Windows: the window no longer opens with its title bar above the screen on displays scaled to 150%.
- Updated the UI library, MyGo, to v0.11.1.
- MCP and the key manager: a host that logs in with a key of the key manager runs agents' commands and gives its load with that key, read from the credential store, as a session does; `list_hosts` and `get_host` show the key's name (`key`, never the key), the new read-only tool `list_keys` lists the key manager's keys and how many hosts use each, and `add_host` and `update_host` take a key by name (`key`, in place of `keyFile`). Agents' commands and their activity work with sessions in any main window, and their approval window shows in the first one.

### 简体中文

- 这个版本合进了官方 Finallyshell 0.6.0。官方的 0.6.0 是 TooonyChen 在这个分支的 0.6.0 之后发布的，版本号相同但内容不同。下面直到 MCP 那一条，都是官方 0.6.0 的内容，这个分支此前没有单独发布过。
- 小文件很多的文件夹上传和下载快了很多：文件夹里的文件最多 64 个同时传，小文件只要三次往返。在往返 30 毫秒的线路上，2000 个小文件上传和下载各约 3 秒，以前要几分钟。把远程文件复制到剪贴板也一样快。下载的文件夹现在包括其中的空文件夹。
- 会话可以放在多个窗口里：会话右键菜单的“移到新窗口”和“移到窗口”，已保存连接右键菜单的“在新窗口打开”；也可以把会话拖出窗口变成新窗口，或拖到另一个窗口上移过去。每个窗口有自己的会话列表。
- 密钥管理：连接管理器里的“密钥管理”按钮把私钥连同它的密码短语一次导入系统的凭据存储，之后连接按名称选用密钥，不再需要密钥文件。
- 新增“选项 › 常规 › 布局”页，用来安排主窗口：服务器监控、会话列表和底部面板可以放在左栏或右栏的上方或下方，或终端下面；在缩略图里拖动，或选一个预设。
- 终端配色可以跟随窗口的外观：“选项 › 终端 › 配色”里的“跟随界面外观”，浅色和深色各选一个配色。默认关闭。
- 登录命令：在连接编辑器的高级部分选一个已保存的快捷命令，每次登录后在第一个终端里运行。
- 把远程文件复制到系统剪贴板：在文件表格里选中文件或文件夹，选“复制”，或按 Ctrl+C（macOS 上是 Cmd+C），复制完成后就可以粘贴到文件管理器里。
- 从剪贴板上传：在文件管理器里复制文件或文件夹，再在文件表格的右键菜单里选“粘贴”，或按 Ctrl+V（macOS 上是 Cmd+V）。
- 把文件和文件夹拖到文件表格或目录树的某个文件夹上，就能在服务器上移动它们。
- 文件面板的右键菜单可以自定义：在“选项 › 文件管理 › SFTP 右键菜单”里调整文件列表和目录树菜单中各项操作和分隔线的顺序，显示或隐藏它们，也可以恢复默认。
- 文件面板的地址栏可以改用面包屑：“选项 › 文件管理 › 地址栏样式”。点路径中的某个文件夹直接过去；点铅笔可以输入或粘贴路径。
- “选项 › 文件管理”里新增可选的“快速删除（rm）”：开启后删除菜单提供“普通删除”和“快速删除（rm）”，后者在服务器上运行 `rm`，删除大量文件和文件夹很快。除非取消勾选“快速删除前确认”，删除前会先问。
- 会话列表标题栏的按钮现在打开连接管理器；本地终端仍然可以从起始页打开。
- 服务器监控在旧内核（CentOS 6）上显示真实的内存用量，以前总是显示 100%。
- Windows：在缩放 150% 的显示器上，窗口打开时标题栏不再跑到屏幕上方。
- 界面库 MyGo 更新到 v0.11.1。
- MCP 支持密钥管理：使用密钥管理里密钥的主机，智能体运行命令和读取负载时会像会话一样从凭据存储读取密钥；`list_hosts` 和 `get_host` 显示密钥的名字（`key`，从不返回密钥本身），新增只读工具 `list_keys` 列出密钥管理里的密钥以及有几台主机在用，`add_host` 和 `update_host` 可以用 `key` 按名字选密钥，代替 `keyFile`。智能体的命令和活动记录可以用于任意主窗口里的会话，审批窗口在第一个主窗口弹出。

## 0.6.0

### English

- This version is a fork of Finallyshell, published at github.com/twelvejie/finallyshell: it updates from there, signed with the fork's own key, and is not the official Finallyshell.
- Coding agents can use your servers through Finallyshell, as an MCP server: turn on Options › MCP (off by default), and paste the command it shows into Claude Code, Codex or another agent. Agents reach the app over a local socket only your user can open, with no network port, and never get a password or a private key: Finallyshell signs in with what it saved.
- Agents can list your saved hosts, read their load (CPU, memory, disks, network, top processes) and export them as an ssh config, and run commands, add, change or delete hosts, start and stop tunnels, and run quick commands. Everything that changes something or runs a command asks you first, in a window that shows the agent, the command or the change, and the servers: Allow, Allow for 1 Hour, Always Allow or Deny; with no answer in 5 minutes, it is denied. Options › MCP lists the agents allowed without asking, with Revoke.
- What agents did is kept for each server, grouped by task, in the new Agents tab of the bottom panel, with each command, its outcome and the end of its output; agents read it before they start. With sync on, "Include coding agents' activity" in Options › Sync (on by default) syncs it in a file of its own beside the sync file, without the commands' output.
- Fast delete in the file panel: Options › File manager › "Enable Fast Delete (rm)", off by default, turns Delete into a menu with Regular Delete and Fast Delete (rm), which removes the selection with `rm -rf` over SSH instead of file by file over SFTP. "Confirm before fast deletion" is on by default.

### 简体中文

- 这个版本是 Finallyshell 的分支，发布在 github.com/twelvejie/finallyshell：从那里更新，用这个分支自己的密钥签名，不是官方的 Finallyshell。
- 编程智能体可以通过 Finallyshell 使用你的服务器，Finallyshell 作为一个 MCP 服务器：在“选项 › MCP”里打开（默认关闭），把页面上的命令粘贴给 Claude Code、Codex 等智能体就行。智能体通过只有你的用户能打开的本地套接字连接应用，不开放网络端口，也拿不到任何密码和私钥：Finallyshell 用自己保存的凭据登录。
- 智能体可以列出你保存的主机、查看负载（CPU、内存、磁盘、网络、占用最多的进程）、导出为 ssh 配置，还可以运行命令、添加、修改或删除主机、启动和停止隧道、运行快捷命令。凡是修改内容或运行命令的操作都会先询问你，窗口里写明是哪个智能体、要运行的命令或要做的修改，以及哪些服务器：可以选择允许、允许 1 小时、始终允许或拒绝；5 分钟没有回应视为拒绝。“选项 › MCP”列出无需询问的智能体，可以撤销。
- 智能体做过的事按服务器、按任务记录在底部面板新增的“智能体”页里，包括每条命令、结果和输出的末尾；智能体开始前会先读一遍。打开同步后，“选项 › 同步”里的“包括编程智能体的活动记录”（默认勾选）会把记录单独存一个文件，放在同步文件旁边同步，不带命令的输出。
- 文件面板支持快速删除：“选项 › 文件管理 › 启用快速删除（rm）”默认关闭，打开后“删除”变成一个菜单，有“普通删除”和“快速删除（rm）”，后者通过 SSH 用 `rm -rf` 删除选中的内容，不用通过 SFTP 一个一个文件删。“快速删除前确认”默认勾选。

## 0.5.0

### English

- Log in with an SSH agent: choose "SSH agent" as a connection's authentication and the login signs with the keys your agent holds (Bitwarden, 1Password, KeePassXC, ssh-agent, the Windows OpenSSH agent), tried in turn, with no key file or password. Jump hosts can use it too. Set the agent's address in Options › General › "SSH agent address"; empty uses `SSH_AUTH_SOCK`, or the OpenSSH agent on Windows. "Check" there and in the connection editor lists the agent's keys.
- Change file permissions over SFTP: "Change permissions…" in the context menu of the file table and the folder tree opens a dialog with Read, Write and Execute for Owner, Group and Others.
- New option "Confirm before closing SSH sessions" in Options › General › Tabs and window, off by default: closing a tab asks first while its SSH session is connected or connecting.
- Select several connections in the connection manager and on the Connections page: Ctrl-click (Cmd-click on macOS) adds or removes a row, and Shift-click selects a range. "Connect Selected" in a selected row's context menu, or Enter, opens the selected connections in tree order; more than 10 ask first. A selected folder does not bring its connections along. Dragging moves the selected rows together.
- "Close all" in the context menu of the session list's blank area closes every session, local terminal and new tab, and the app stays open. With "Confirm before closing SSH sessions" on, it asks once while an SSH session is connected or connecting.
- Sort the file table by clicking Name, Size, Type, Modified or Permissions in its header; clicking the same header again reverses the order. Folders stay before files, and each session keeps its own sort while it is open.
- Search the current folder: the magnifier button after the path bar opens a field, and the file table shows only the files and folders whose name contains the text, ignoring case. Escape or the field's × clears it. Subfolders are not searched, and another folder starts with no search.
- The bottom panel's "Open in its own tab" is replaced by two buttons at the right end of its tabs: "Maximize panel" shows the panel in place of the terminal, without changing the session list, and "Restore panel" brings the terminal back; "Open in new window" moves the panel to a window of its own, and the main window shows the session's terminal alone until that window is closed.
- The file editor is an ordinary window beside the main window instead of staying above it: whichever of the two you click comes to the front, so the terminal can be used while a file is open, and the editor can be minimized or moved to another display.
- Reconnecting a session keeps the terminal's earlier output and scrollback, in the tab and in each split pane; the new shell's output follows below.
- Ctrl+I, Ctrl+M and Ctrl+[ in the terminal send Tab, Enter and Esc again, as shells and editors such as Vim expect.
- macOS: the command bar's history opens with Cmd+Shift+H; Option+H typed a character instead.
- Intel Macs draw with the GPU again, which makes the window smoother.
- Downloading a folder as an archive works from servers running macOS.
- Saving an edited file keeps each line's ending (LF, CRLF or a lone CR), so in a file whose lines end in different ways only what you edited changes. The editor's status bar shows "Mixed" when the endings differ; choosing LF or CRLF there converts every line.
- Updated Go to 1.27.4 and the brotli and x/net libraries, which fixes two security advisories in code the app uses.
- A quick command's button keeps its name readable: the gray command preview takes only the room that is left, and the tooltip shows the name above the whole command.

### 简体中文

- 支持用 SSH Agent 登录：连接的认证方式选“SSH Agent”，登录时用 agent 里的私钥签名（Bitwarden、1Password、KeePassXC、ssh-agent、Windows 的 OpenSSH agent），依次尝试，不需要私钥文件和密码。跳板机也可以用。agent 的地址在“选项 › 常规 › SSH Agent 地址”里填写；留空就读 `SSH_AUTH_SOCK`，Windows 上用 OpenSSH 的 agent。那里和连接编辑器里的“检测”会列出 agent 里的私钥。
- 可以通过 SFTP 修改文件权限：文件列表和文件夹树的右键菜单新增“修改权限…”，在对话框里勾选所有者、组和其他的读取、写入、执行。
- “选项 › 常规 › 标签和窗口”新增“关闭 SSH 会话前确认”，默认关闭：打开后，SSH 会话已连接或正在连接时，关闭标签会先询问。
- 连接管理器和“连接”页可以多选：Ctrl 点选（macOS 用 Cmd）添加或取消一行，Shift 点选连续范围。右键已选中的行点“连接所选”，或按 Enter，按树的顺序打开选中的连接；超过 10 个先确认。选中文件夹不会带上里面的连接。拖动时选中的行一起移动。
- 在会话列表的空白处右键，选“关闭全部”，关闭所有会话、本地终端和新标签页，程序不退出。打开了“关闭 SSH 会话前确认”时，只要有已连接或正在连接的 SSH 会话，就先问一次。
- 文件列表可以排序：点表头的“文件名”“大小”“类型”“修改时间”或“权限”，再点同一列反转顺序。文件夹始终排在文件前面，每个会话在打开期间保持自己的排序。
- 可以搜索当前文件夹：点路径栏后面的放大镜按钮展开搜索框，文件列表只显示名称包含所输文字的文件和文件夹，不区分大小写。按 Esc 或点搜索框的 × 清空搜索。不搜索子文件夹，进入其他文件夹时不带搜索。
- 底部面板的“在单独的标签中打开”换成标签栏右端的两个按钮：“放大面板”让面板代替终端显示，会话列表不变，“还原面板”让终端回来；“在新窗口打开”把面板挪到一个独立的窗口，关掉这个窗口之前，主窗口只显示这个会话的终端。
- 文件编辑器改成和主窗口并排的普通窗口，不再压在主窗口上面：点哪个窗口，哪个就到前面，所以文件开着也能用终端，编辑器也可以最小化或放到另一块屏幕。
- 重新连接会话时，终端之前的输出和回滚内容都会保留，标签和每个分屏都是；新 shell 的输出接在下面。
- 终端里的 Ctrl+I、Ctrl+M 和 Ctrl+[ 重新发送 Tab、回车和 Esc，和 shell、Vim 等编辑器预期的一致。
- macOS：命令栏的历史列表改用 Cmd+Shift+H 打开；原来的 Option+H 只会输入一个字符。
- Intel Mac 重新使用 GPU 绘制，窗口更流畅。
- 从运行 macOS 的服务器把文件夹打包下载，现在可以正常完成。
- 保存修改过的文件时，每一行保持原来的换行符（LF、CRLF 或单独的 CR），所以各行换行符不一样的文件也只改动修改过的地方。编辑器状态栏在各行换行符不一样时显示“混合”；在那里选 LF 或 CRLF 会转换每一行。
- Go 升级到 1.27.4，brotli 和 x/net 库也已更新，修复了应用用到的代码中的两个安全公告。
- 快捷命令的按钮优先显示名称：灰色的命令预览只占剩下的位置，悬停提示在完整命令上方显示名称。

## 0.4.0

### English

- Split a session's terminal into panes, each another shell on the same server over the same connection, with no new login. Use the new Split button at the right end of the command bar, the session's context menu, or the keys: Cmd+D / Cmd+Shift+D on macOS, Alt+Shift+= / Alt+Shift+- on Windows and Linux. Panes split again in any direction; drag the dividers to resize them. The focused pane has a blue border and the others are dimmed; click a pane or use Cmd+Option+arrows (Alt+arrows) to move between them, and "Zoom this pane" (Cmd+Shift+Enter, Ctrl+Shift+X) to fill the terminal with one for a while. Cmd+W (Ctrl+Shift+W) closes the focused pane first. Reconnecting reopens every pane in the same layout.
- Drag a pane by the grip at its top middle onto another pane to move it there: drop it on that pane's top, bottom, left or right side. "Move pane" in the pane menu swaps it with a neighbor.
- Local terminal: the terminal button next to "+" in the session list, or "Local terminal" on the start page, opens a shell on this computer, to try something without leaving the app. The command bar, the Commands tab and the command editor work there. Choose the program in Options › Terminal › "Local terminal program", such as `wsl.exe`, `cmd.exe` or `fish -l`; empty runs your login shell, or PowerShell on Windows.
- Command editor in the Commands tab, as in FinalShell: write a few lines and send them without saving them as a command. Send (Cmd+Enter, Ctrl+Enter) sends the lines you selected, whole, or everything; "Save as command" keeps them as a button. The text is kept after a restart.
- Send commands to several sessions: "Send to" in the Commands tab and in the command editor chooses the current session, all sessions or the sessions you check, and asks once before the first send. The command bar always sends to the current session only.
- "Connect all" in a folder's context menu, in the connection manager and on the Connections page, opens every connection in the folder and its subfolders; more than 10 ask first.
- Arrange the window: hide the bottom panel down to its tabs with the button at the end of its tabs or Cmd+J (Ctrl+Shift+J), and move it to the right of the terminal from its tabs' context menu. Right-click the server monitor to move it to the right side too, and to choose which of its parts show.
- Connections that sit quiet no longer get dropped by routers, firewalls or proxies: each connection sends a keepalive every 30 seconds, and a server that stops answering shows "Connection lost" instead of a tab that looks connected. Change the interval, or turn it off with 0, in Options › General.
- Linux on ARM64: there are now arm64 builds, a `.deb` for Debian and Ubuntu and a `.tar.gz` with `install.sh` for other distributions.

### 简体中文

- 会话的终端可以分屏，每个分屏是同一台服务器上的另一个 shell，走同一个连接，不用重新登录。用命令栏最右边新增的“分屏”按钮、会话的右键菜单，或者快捷键：macOS 上 Cmd+D / Cmd+Shift+D，Windows 和 Linux 上 Alt+Shift+= / Alt+Shift+-。分屏可以横竖混着继续切，拖动分隔条调整大小。获得焦点的分屏有蓝色边框，其他分屏稍微变暗；点一下分屏，或用 Cmd+Option+方向键（Alt+方向键）切换焦点；“放大此分屏”（Cmd+Shift+Enter、Ctrl+Shift+X）让一个分屏暂时占满终端。Cmd+W（Ctrl+Shift+W）先关闭获得焦点的分屏。重新连接时每个分屏都会重开，布局不变。
- 按住分屏顶部中间的把手，把它拖到另一个分屏的上、下、左、右边，就挪到了那里。分屏菜单里的“移动分屏”可以和相邻的分屏交换位置。
- 本地终端：会话列表里“+”旁边的终端按钮，或起始页上的“本地终端”，在本机打开一个 shell，不用离开应用就能试点东西。命令栏、“命令”页和命令编辑器在里面都能用。在“选项 › 终端 › 本地终端程序”里可以换程序，比如 `wsl.exe`、`cmd.exe` 或 `fish -l`；留空运行你的登录 shell，Windows 上运行 PowerShell。
- “命令”页新增命令编辑器，和 FinalShell 一样：写几行命令，不用存成快捷命令就能直接发送。“发送”（Cmd+Enter、Ctrl+Enter）发送选中的那几行（按整行），没有选中就发送全部；“存为命令”把它们存成按钮。重启后内容还在。
- 命令可以发给多个会话：“命令”页和命令编辑器里的“发送到”可以选当前会话、全部会话或勾选的会话，第一次发送前会确认。命令栏永远只发给当前会话。
- 连接管理器和“连接”页里文件夹的右键菜单新增“全部连接”，打开文件夹及其子文件夹里的每个连接；超过 10 个会先确认。
- 窗口布局可以调整：底部面板可以收起到只剩标签栏（标签栏末尾的按钮，或 Cmd+J / Ctrl+Shift+J），标签栏的右键菜单可以把它移到终端右侧。右键服务器监控面板，可以把它也移到右侧，还可以选择显示哪些部分。
- 空闲的连接不再被路由器、防火墙或代理断开：每个连接每 30 秒发送一次保活消息，服务器不再回应时显示“连接已断开”，而不是看起来还连着。间隔可以在“选项 › 常规”里修改，设为 0 关闭。
- Linux ARM64：新增 arm64 版本，Debian 和 Ubuntu 用 `.deb`，其他发行版用 `.tar.gz` 和 `install.sh`。

## 0.3.0

### English

- New Commands tab in the bottom panel, like FinalShell's quick commands: keep the commands you use often as buttons, sorted into groups, and a click sends one to the current session. A command can have several lines, which run one after another; turn off "Press Enter after each line" to leave the last line at the prompt for you to check. "New command" opens the editor. Search by name or command, drag a button to reorder it or onto a group to move it there, and right-click it to edit, duplicate or delete it, or to put it in the command bar. The commands are the same for every host.
- New Connections page in the bottom-left panel: the switch "Sessions (N) | Connections" at its top shows the connection manager's folders and connections in the main window, next to the terminal. Double-click a connection, or select it and press Enter, to open a session; search by name, address, user or notes; right-click or drag to edit, rename, move or delete, as in the connection manager. A dot after a name shows that it has a session open. Ctrl+Shift+E (Cmd+Shift+E on macOS) switches between the sessions and the connections.
- A session tab shows the logo of the coding agent running in its shell, such as Claude Code, Codex or Gemini CLI, so several tabs to the same server are easy to tell apart; hover over the logo for the agent's name. It works on Linux servers, as it reads `/proc`, and doesn't see an agent inside `tmux` or `screen`. It is on by default; turn it off with "Show the coding agent running in each tab" in Options › Terminal.
- The IP location data (ip2region, IPv4) downloads from jsDelivr when GitHub can't be reached, as often happens in mainland China. When both fail, the bar names each host and what it answered.
- Trace Route with NextTrace shows each hop as it arrives, instead of all of them when the trace ends.
- The dividers of the Processes and Network tabs keep their positions after a restart, as the window's other dividers do.

### 简体中文

- 底部面板新增“命令”页，相当于 FinalShell 的快捷命令：把常用的命令存成按钮，按分组整理，点一下就发给当前会话。命令可以有多行，逐行执行；关掉“每行发送后按回车”时，最后一行停在提示符后面，等你检查后自己按回车。“新建命令”打开编辑器。可以按名称或命令内容搜索，拖动按钮调整顺序，拖到分组上就移进那个分组；右键按钮可以编辑、复制、删除，或者放进命令输入框。所有主机共用同一份命令。
- 左下面板新增“连接”页：顶部的切换按钮“会话 (N) | 连接”在主窗口里、终端旁边显示连接管理器的文件夹和连接。双击连接，或选中后按 Enter，打开会话；可以按名称、地址、用户名或备注搜索；右键菜单和拖动可以像在连接管理器里一样编辑、重命名、移动和删除。开着会话的连接名称后面有一个点。Ctrl+Shift+E（macOS 上是 Cmd+Shift+E）在会话和连接之间切换。
- 会话标签上显示它的 shell 里正在运行的编程智能体的图标，例如 Claude Code、Codex、Gemini CLI，连到同一台服务器的几个标签一眼就能分清；鼠标悬停在图标上显示智能体的名称。它从 `/proc` 读取，所以支持 Linux 服务器，看不到 `tmux` 或 `screen` 里运行的智能体。默认打开，可以在“选项 › 终端”里关掉“在标签上显示其中运行的编程智能体”。
- IP 归属地数据（ip2region，IPv4）在 GitHub 连不上时改从 jsDelivr 下载，中国大陆常常是这种情况。两处都失败时，提示条列出每个主机和它的回应。
- 用 NextTrace 路由追踪时，每一跳随到随显示，不用等追踪结束才一起出来。
- “进程”和“网络”页的分隔条位置在重启后保留，和窗口里其他分隔条一样。

## 0.2.2

### English

- Command bar under the terminal, as in FinalShell: type a command and Enter sends it to the shell. Tab lists the server's folder for the path you are typing, or the commands on its PATH for the first word. Up, Alt+H or the History button lists the commands you sent to that host before and those in its shell history, and Left and Right pick one word out of a command. Ctrl+Shift+L (Cmd+Shift+L on macOS) moves the keyboard to the bar and back. Turn it, or any part of it, off in Options › Terminal › Command bar.
- The file panel follows the shell: after `cd` in the terminal it opens the same folder. The toggle after the home button in the panel's toolbar turns this off. Shells that report their folder (OSC 7) work anywhere; for the others the folder is read from `/proc`, so on Linux servers.
- New Processes tab at the bottom right: every process of the server, sortable and filterable, refreshed every 2 seconds. Open one to see its command line, executable, working directory and environment, and send it a signal or kill it after confirming. A click on the side panel's process list opens it.
- New Network tab: the ports processes listen on, who is connected to them and how much each uploads and downloads. Agree to download ip2region's location data (about 11 MB) to see where the peers are; online lookups are off unless you turn them on in Options › Network monitor. "Trace Route" traces the route from the server with NextTrace, or `traceroute`/`tracepath` when NextTrace is not installed.
- "Open in its own tab", at the right end of the bottom panel's tabs, shows the bottom panel in a row of its own under the session, using the whole right side, for the tall tables of Processes and Network. It is the same session, not a second connection.
- Rename a session tab for this run with "Rename" in its context menu or F2, to tell apart several tabs open to the same server. The name is not saved, and "Reset name" goes back to the host's name.
- "Download as archive" and "Upload as archive…" in the file panel's context menus send a folder of many small files packed with tar and gzip as it streams, much faster than one file at a time over SFTP. When the server has no `tar`, "Retry over SFTP" sends it the usual way.
- Sync connections and settings between computers through storage of your own: a GitHub gist, a WebDAV folder (Jianguoyun, Nextcloud...) or S3-compatible storage (Cloudflare R2, Backblaze B2...). Everything is encrypted on your computer with a sync password only you know, and saved passwords are synced only if you choose to. It is off until you set it up in Options › Sync.
- The network speed graph's interface name opens a menu to choose which interfaces it shows, one or several summed; the choice is kept per host. By default it shows the busiest one.
- macOS on Intel: there is now an `amd64` build for Intel Macs.
- The empty start page, shown before any connection is added, has a "Connection manager" button, to import connections from another client first.

### 简体中文

- 终端下面多了命令输入框，和 FinalShell 一样：输入命令，回车发给 shell。Tab 列出正在输入的路径所在的服务器文件夹，在第一个词上则列出服务器 PATH 里的命令。↑、Alt+H 或“历史”按钮列出以前发给这台主机的命令和它的 shell 历史，← → 可以从一条命令里只取一个词。Ctrl+Shift+L（macOS 上是 Cmd+Shift+L）在输入框和终端之间切换键盘焦点。用不上的话，在“选项 › 终端 › 命令输入框”里关掉它，或者只关掉其中一部分。
- 文件面板跟随终端目录：在终端里 `cd` 之后，文件面板也进入同一个文件夹。文件面板工具栏里主目录按钮后面的开关可以关掉它。会报告当前目录（OSC 7）的 shell 在哪都能用；其他 shell 要从 `/proc` 读目录，所以只支持 Linux 服务器。
- 右下角新增“进程”页：列出服务器的所有进程，可排序、可筛选，每 2 秒刷新。打开一个进程能看它的命令行、可执行文件、工作目录和环境变量，确认后可以发送信号或结束它。点左侧面板的进程列表也会打开这一页。
- 新增“网络”页：进程监听的端口、谁连着它们、各自上传下载多少。同意下载 ip2region 位置数据（约 11 MB）后显示对端的归属地；在线查询默认关闭，要在“选项 › 网络监控”里打开。“路由追踪”在服务器上用 NextTrace 追踪路由，没装 NextTrace 时改用 `traceroute` 或 `tracepath`。
- 底部面板标签栏右端的“在单独的标签中打开”，会在会话下面多出一行，用整个右侧显示底部面板，方便看“进程”“网络”这类需要高度的表格。它还是同一个会话，不是新的连接。
- 会话标签可以临时改名：右键菜单里的“重命名”或按 F2，方便区分连到同一台服务器的多个标签。名字不会保存，“恢复原名”可以改回主机名。
- 文件面板右键菜单里的“打包下载”和“打包上传…”，用 tar 和 gzip 边打包边传，传大量小文件的文件夹比 SFTP 逐个传快得多。服务器上没有 `tar` 时，可以“改用 SFTP 重试”。
- 连接和设置可以在多台电脑之间同步，用的是你自己的存储：GitHub gist、WebDAV 文件夹（坚果云、Nextcloud 等）或 S3 兼容存储（Cloudflare R2、Backblaze B2 等）。所有内容在本机用只有你知道的同步密码加密，已保存的密码只有你勾选了才会同步。在“选项 › 同步”里设置之前不会启用。
- 网速图右上角的网卡名可以打开菜单，选择显示哪块网卡，也可以多选求和；每台主机分别记住。默认显示流量最大的那块。
- macOS Intel：新增给 Intel 芯片 Mac 用的 `amd64` 版本。
- 还没添加任何连接时，空白的起始页多了“连接管理器”按钮，可以先从其他客户端导入连接。

## 0.2.1

### English

- Finallyshell now checks for new versions and updates itself in place. It checks automatically, which you can turn off in Options › General, and "Check for Updates…" is in Options › General, in the tray icon's menu and, on macOS, in the app menu. The `.deb` package is still updated by installing the new `.deb`.
- Version 0.2.0 cannot update itself, so install 0.2.1 by hand this once. Later versions update themselves.
- Dark mode: choose System, Light or Dark in Options › General › Appearance. System, the default, follows your computer, title bars included. The terminal keeps its own color scheme.
- The "Import connections" window has an "Import from" choice, and besides FinalShell it now reads:
  - Xshell sessions, with their folders. On Windows its Sessions folder is found by itself; to import an `.xts` export, choose the folder that holds it.
  - SecureCRT sessions, with their folders. Its config folder is found where SecureCRT keeps it by default; if you moved it, choose the Config folder, its Sessions folder or any folder inside that.
  - MobaXterm sessions, with their folders, from `MobaXterm.ini` or from an `.mxtsessions` or `.moba` export.
  - OpenSSH's `~/.ssh/config`: each `Host` alias becomes a connection with its `HostName`, `Port`, `User` (your local user name when it has none) and first `IdentityFile`. `Include` is followed, globs included, `Host *` and other patterns apply as they do in `ssh`, and `Match` blocks are skipped. A `ProxyJump` to another host of the file becomes its jump host when that host is imported too or is already in Finallyshell.
  - A server list in a CSV, TSV, text or Excel (`.xlsx`) file, with column headers in English or Chinese. "Save template…" writes a `servers.csv` to fill in. Passwords in the list go to the system keychain, never to `hosts.json`. Old `.xls` workbooks are not read: save them as `.xlsx` or CSV.
- Xshell, SecureCRT and MobaXterm encrypt the passwords they keep, so passwords are not imported: you are asked for each one the first time you connect. A host whose key is kept in the other client's own key store needs its key file chosen after importing.
- In the file panel, right-click the file list or the folder tree to create folders and files, rename (F2) and delete (Delete, or Cmd+Backspace on macOS). A rename never replaces an existing file.
- The README and the documentation are now also in Simplified Chinese.

### 简体中文

- Finallyshell 现在会检查新版本，并直接更新自己。默认自动检查，不需要的话可以在“选项 › 常规”里关掉；“检查更新…”在“选项 › 常规”和托盘图标的菜单里，macOS 上还在应用菜单里。`.deb` 安装包还是要靠安装新的 `.deb` 来更新。
- 0.2.0 自己没法更新，这次请手动安装 0.2.1，以后的版本会自动更新。
- 深色模式：在“选项 › 常规 › 外观”里选“跟随系统”“浅色”或“深色”。默认跟随系统，标题栏也跟着变。终端仍然用它自己的配色。
- “导入连接”窗口多了“导入来源”，除了 FinalShell，现在还能导入：
  - Xshell 的会话，连同文件夹结构。在 Windows 上会自动找到它的 Sessions 文件夹；要导入 `.xts` 导出文件，选它所在的文件夹就行。
  - SecureCRT 的会话，连同文件夹结构。SecureCRT 默认放配置文件夹的地方会自动找；挪过位置的话，选它的 Config 文件夹、里面的 Sessions 文件夹，或者 Sessions 里的任意文件夹。
  - MobaXterm 的会话，连同文件夹结构，从 `MobaXterm.ini`，或者导出的 `.mxtsessions`、`.moba` 文件里读。
  - OpenSSH 的 `~/.ssh/config`：每个 `Host` 别名成为一个连接，带上 `HostName`、`Port`、`User`（没写就用本机的用户名）和第一个 `IdentityFile`。会读取 `Include`（支持通配符），`Host *` 等通配模式的设置和在 `ssh` 里一样生效，`Match` 块会跳过。`ProxyJump` 指向文件里的另一个主机时，只要那个主机也一起导入，或者已经在 Finallyshell 里，就会设成跳板机。
  - CSV、TSV、文本或 Excel（`.xlsx`）文件里的服务器列表，表头写中文或英文都可以。“保存模板…”会导出一个 `servers.csv`，照着填就行。表里的密码存进系统的密钥库，不会写进 `hosts.json`。旧的 `.xls` 文件读不了，请另存为 `.xlsx` 或 CSV。
- Xshell、SecureCRT 和 MobaXterm 都把密码加密保存，所以密码不会导入，第一次连接时会问你。私钥存在这些软件自己密钥库里的主机，导入后要自己选一下私钥文件。
- 文件面板里，在文件列表或目录树上点右键，就能新建文件夹和文件、重命名（F2）、删除（Delete，macOS 上也可以用 Cmd+Backspace）。重命名不会覆盖已有的文件。
- README 和文档有了简体中文版。
