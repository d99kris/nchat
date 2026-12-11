nchat
=====

[Español](README.es.md)

| **Linux** | **Mac** |
|-----------|---------|
| [![Linux](https://github.com/d99kris/nchat/workflows/Linux/badge.svg)](https://github.com/d99kris/nchat/actions?query=workflow%3ALinux) | [![macOS](https://github.com/d99kris/nchat/workflows/macOS/badge.svg)](https://github.com/d99kris/nchat/actions?query=workflow%3AmacOS) |

nchat is a terminal-based multi-protocol messaging client for Linux and macOS
with support for Telegram, WhatsApp and Signal.

<p align="center">
  <img alt="screenshot nchat" src="doc/screenshot-nchat.png" width="738"><br>
  <sub>nchat with the pastel-blue theme, see <a href="https://github.com/d99kris/nchat/wiki/Themes">Themes</a> for more.</sub>
</p>

Features
--------
- Send and receive markdown formatted messages
- Reply, delete, edit and forward messages
- Mention users in group chats
- Send and display message reactions
- View and save media (documents, photos, videos)
- Show message read and edited indicators
- Show user status (online, away, typing)
- Jump to next unread chat
- Archive, pin and delete chats
- Search messages within a chat
- List dialogs for chats, contacts, emojis, files
- Message history cache with text export
- Desktop notifications for new messages
- Toggle textized vs. graphical emojis
- Customizable themes and key bindings


Quick Install
=============
Pre-built binary for Linux and macOS:

    curl -fsSL https://raw.githubusercontent.com/d99kris/nchat/master/utils/install.sh | bash

For other installation options, see the sections below.


Usage
=====
Usage:

    nchat [OPTION]

Command-line Options:

    -d, --confdir <DIR>    use a different directory than ~/.config/nchat
    -e, --verbose          enable verbose logging
    -ee, --extra-verbose   enable extra verbose logging
    -h, --help             display this help and exit
    -k, --keydump          key code dump mode
    -m, --devmode          developer mode
    -r, --remove           remove chat protocol account
    -s, --setup            set up chat protocol account
    -t, --theme [THEME]    install color theme, or select from list of
                           available themes if not specified
    -u, --upgrade [VER]    upgrade release binary to latest or given version
    -v, --version          output version information and exit
    -x, --export <DIR>     export message cache to specified dir

Interactive Commands:

    PageDn      history next page
    PageUp      history previous page
    Tab         next chat
    Sh-Tab      previous chat
    Ctrl-f      jump to unread chat
    Ctrl-g      toggle show help bar
    Ctrl-l      toggle show contact list
    Ctrl-n      goto chat
    Ctrl-p      toggle show top bar
    Ctrl-q      quit
    Ctrl-s      insert emoji
    Ctrl-t      send file
    Ctrl-x      send message
    Ctrl-y      toggle show emojis
    KeyUp       select message
    Esc <key>   alternative to Alt-<key>
    Alt-@       insert mention
    Alt-a       archive current chat
    Alt-d       delete/leave current chat
    Alt-e       external editor compose
    Alt-i       auto-compose reply
    Alt-n       search contacts
    Alt-p       pin/unpin current chat
    Alt-t       external telephone call
    Alt-/       find in chat
    Alt-?       find next in chat
    Alt-$       external spell check
    Alt-,       decrease contact list width
    Alt-.       increase contact list width

Interactive Commands for Selected Message:

    Ctrl-d      delete selected message
    Ctrl-r      download attached file
    Ctrl-v      open/view attached file
    Ctrl-w      open link
    Ctrl-x      send reply to selected message
    Ctrl-z      edit selected message
    Alt-c       copy selected message to clipboard
    Alt-q       jump to quoted/replied message
    Alt-r       forward selected message
    Alt-s       add/remove reaction on selected message
    Alt-w       external message viewer

Interactive Commands for Text Input:

    Ctrl-a      move cursor to start of line
    Ctrl-c      clear input buffer
    Ctrl-e      move cursor to end of line
    Ctrl-k      delete from cursor to end of line
    Ctrl-u      delete from cursor to start of line
    Alt-Left    move cursor backward one word
    Alt-Right   move cursor forward one word
    Alt-Backsp  delete previous word
    Alt-Delete  delete next word
    Alt-Tab     insert tab (four spaces)
    Alt-c       copy input buffer to clipboard (if no message selected)
    Alt-v       paste into input buffer from clipboard
    Alt-x       cut input buffer to clipboard


Supported Platforms
===================
nchat is developed and tested on Linux and macOS. Current version has been
tested on:

- macOS Sequoia 15.5
- Ubuntu 24.04 LTS


Install using Package Manager
=============================

macOS
-----
**Build / Install Stable Release using Brew**

    brew tap d99kris/nchat
    brew install nchat

Optionally one can disable protocols using `--without-whatsapp` and
`--without-telegram`, for example:

    brew install nchat --without-telegram


Arch Linux
----------
**Build / Install Latest Git**

    yay -S nchat-git

**Build / Install Stable Release**

    yay -S nchat

**Install Pre-built Binary**

    yay -S nchat-bin


Install Pre-built Binary
========================
Experimental support for Linux (glibc >= 2.28 or musl) x86_64 and arm64, as
well as macOS arm64.

**Install**

    curl -fsSL https://raw.githubusercontent.com/d99kris/nchat/master/utils/install.sh | bash

**Upgrade**

    nchat -u

Upgrades to the latest release, or to a specified release, e.g. `nchat -u 5.20.37`.

**Uninstall**

    curl -fsSL https://raw.githubusercontent.com/d99kris/nchat/master/utils/uninstall.sh | bash

**Install Location**

Installs to `~/.local/{bin,share}`. Override via the `NCHAT_PREFIX` environment
variable, e.g.:

    export NCHAT_PREFIX=/usr/local


Build from Source
=================
nchat consists of a large code-base (mainly the Telegram library tdlib), so be
prepared for a relatively long first build time.

**Get Source**

    git clone https://github.com/d99kris/nchat && cd nchat

Using make.sh script
--------------------
If using macOS, Alpine, Arch, Fedora, Gentoo, Raspbian, Ubuntu or Void, one
can use the `make.sh` script provided.

**Dependencies**

    ./make.sh deps

**Build / Install**

    ./make.sh build && ./make.sh install

**Install Location**

Installs to a system prefix such as `/usr/local`. Override via the
`NCHAT_PREFIX` environment variable (a user-writable prefix installs without
sudo/doas), e.g.:

    export NCHAT_PREFIX=~/.local

Manually
--------
**Dependencies**

macOS

    brew install gperf cmake openssl ncurses ccache readline help2man sqlite libmagic go

Arch

    sudo pacman -S ccache cmake file go gperf help2man ncurses openssl readline sqlite zlib base-devel

Debian-based (Ubuntu, Raspbian, etc)

    sudo apt install ccache cmake build-essential gperf help2man libreadline-dev libssl-dev libncurses-dev libncursesw5-dev ncurses-doc zlib1g-dev libsqlite3-dev libmagic-dev golang

Fedora

    sudo dnf install git cmake clang golang ccache file-devel file-libs gperf readline-devel openssl-devel ncurses-devel sqlite-devel zlib-devel

Gentoo

    sudo emerge -n dev-util/cmake dev-util/ccache dev-util/gperf sys-apps/help2man sys-libs/readline dev-libs/openssl sys-libs/ncurses sys-libs/zlib dev-db/sqlite sys-apps/file dev-lang/go

Void

    sudo xbps-install base-devel go ccache cmake gperf help2man libmagick-devel readline-devel sqlite-devel file-devel openssl-devel

**Extra Dependencies**

For Wayland-based systems install `wl-clipboard` to enable clipboard
functionality.

To support pasting images directly from clipboard `libpng-dev` is needed. On
X11 systems `libxcb1-dev` and `libx11-dev` are needed as well.

**Build**

    mkdir -p build && cd build && cmake .. && make -s

**Install**

    sudo make install

Advanced Build Options
----------------------
By default nchat requires ~3.5GB RAM to build using G++ and ~1.5GB RAM with
clang++, but it is possible to reduce the memory needed,
see [Building on Low Memory Systems](/doc/LOWMEMORY.md).

When building from source, all features except Signal support are enabled by
default. To enable Signal, see [Signal](/doc/SIGNAL.md); for other feature
flags, see [Feature Flags](/doc/FLAGS.md).


Getting Started
===============
In order to configure / setup an account one needs to run nchat in setup mode:

    nchat --setup

The setup mode prompts for phone number, which shall be entered with country
code. Example:

    $ nchat --setup
    Protocols:
    0. Dummy
    1. Telegram
    2. WhatsAppMd
    3. Signal
    4. Exit setup
    Select protocol (4): 1

    Phone number (ex. +6511111111): +6511111111

    Authentication methods:
    1. QR code in image viewer  (~/.config/nchat/temp/qr.png)
    2. QR code in terminal
    3. Login code
    Select method (1):

    Open Telegram on your phone, go to Settings -> Devices
    and click Link Desktop Device and scan the QR code.
    ...
    Succesfully set up profile Telegram_+6511111111

The setup mode then asks for the authentication method: QR code in an image
viewer, QR code in the terminal, or login code / pairing code
(Telegram/WhatsApp). Pressing Enter selects the default, which is the image
viewer if a GUI is detected, otherwise the terminal (see FAQ below). The QR
code should be scanned using the official app on the primary device.

If unsure of what phone number to enter, open the official app on the phone
and look for the phone number under Settings or Profile section, and use
the number displayed there (omitting spaces, so for the below screenshot
the number to enter is `+6511111111`). Environment variable
`NCHAT_PHONE_NUMBER` allows setting a default phone number.

![screenshot telegram phone](/doc/screenshot-phone.png)

Once the setup process is completed, the main UI of nchat will be loaded.

In order to set up multiple protocols/profiles, exit nchat and perform the
setup step again. To remove a protocol account, use `nchat --remove`.


Troubleshooting
===============
Refer to [Debugging](/doc/DEBUGGING.md) for details.


Telegram Group
==============
A Telegram group [https://t.me/nchatusers](https://t.me/nchatusers) is
available for users to discuss nchat usage and related topics.


Security
========
User data is stored locally in `~/.config/nchat`. Default file permissions
only allow user access, but anyone who can gain access to a user's private
files can also access the user's personal nchat data. To protect against
the most simple attack vectors it may be suitable to use disk encryption and
to ensure `~/.config/nchat` is not backed up unencrypted.


Configuration
=============
The following configuration files (listed with current default values) can be
used to configure nchat.

~/.config/nchat/app.conf
------------------------
This configuration file holds general application settings. Default content:

    assert_abort=0
    attachment_prefetch=1
    attachment_send_type=1
    cache_enabled=1
    cache_read_only=0
    clipboard_copy_command=
    clipboard_has_image_command=
    clipboard_paste_command=
    clipboard_paste_image_command=
    coredump_enabled=0
    downloads_dir=
    emoji_list_all=0
    link_send_preview=1
    logdump_enabled=0
    mentions_quoted=1
    message_delete=1
    proxy_host=
    proxy_pass=
    proxy_port=
    proxy_user=
    qr_open_command=
    timestamp_iso=0
    use_pairing_code=0
    use_qr_terminal=0
    version_used=

### assert_abort

Specifies whether to abort execution (crash) if assertions fail. Primarily
intended for debugging.

### attachment_send_type

Specifies how attachments are sent:

    0 = send all attachments as document type (typically preserves file content)
    1 = detect file type (audio, video, image, document) and send as that type <- default
    2 = like 1, but when sending just a file (no text or quote), webp files are
        sent as stickers and mp4/m4v files as borderless auto-playing "GIFs"

### attachment_prefetch

Specifies level of attachment prefetching:

    0 = no prefetch (download upon open/save)
    1 = selected (download upon message selection) <- default
    2 = all (download when message is received)

### cache_enabled

Specifies whether to enable cache functionality.

### cache_read_only

Specifies whether to access cache read-only. Primarily intended for debugging.

### clipboard_*_command

Specifies custom clipboard commands to be used instead of system clipboard.
Refer to [Clipboard](/doc/CLIPBOARD.md) for details.

### coredump_enabled

Specifies whether to enable core dumps on application crash.

### downloads_dir

Specifies a custom downloads directory path to save attachments to. If not
specified, the default dir is `~/Downloads` if exists, otherwise `~`.

### emoji_list_all

Specifies whether the emoji dialog should list all emoji names, including
alternative names (aliases). It otherwise lists one name per emoji.

### link_send_preview

Specifies whether to enable preview for links in messages sent (Telegram only).

### logdump_enabled

Specifies whether to dump warning and error log messages to stdout upon exit.

### mentions_quoted

Specifies whether to use bracket quoting for display-name mentions with spaces.

### message_delete

Specifies handling of message deletion by other users (WhatsApp and Signal):

    1 = erase message <- default
    2 = replace message text with `[This message was deleted]`
    3 = prefix message text with `[This message was deleted]`

Messages deleted by oneself are always erased locally regardless of this
setting. Deleting messages already marked deleted erases them locally.

### proxy_

SOCKS5 proxy server details. To enable proxy usage the parameters `host` and
`port` are required, while `user` and `pass` are optional (depending on the
SOCKS server). Note: In order to use a proxy while setting up nchat the first
time, it is recommended to first run nchat without arguments (`nchat`) for its
config dir to be created, and then edit proxy settings in
`~/.config/nchat/app.conf` as needed, before running `nchat -s` to setup an
account.

### qr_open_command

Specifies a custom command to use for opening/viewing the QR code image during
setup. The command shall include `%1` which will be replaced by the filename
to open. If not specified, the following default commands are used:

Linux: `xdg-open >/dev/null 2>&1 '%1' &`

macOS: `open '%1' &`

To use it for the first setup, run nchat once without arguments, so the config
file is created, then set it and run `nchat -s`.

### timestamp_iso

Specifies whether to use ISO-style timestamps (`YYYY-MM-DD HH:MM`) in the UI
and at export of chat history. By default nchat uses a dynamic "human-friendly"
format:

- `HH:MM` for timestamps on same date as today, e.g. `19:00`
- `DAY HH:MM` for timestamps in the last week, e.g. `Mon 19:00`
- `DD MMM HH:MM` for timestamps in the current year, e.g. `14 Nov 19:00`
- `DD MMM YYYY HH:MM` for timestamps in non-current year, e.g. `14 Nov 2022 19:00`
- `DD MMM YYYY HH:MM` for timestamps during export, e.g. `14 Nov 2022 19:00`

### use_pairing_code

Stores the environment variable flag `USE_PAIRING_CODE` if set during setup.
It specifies whether pairing code / login code is the default
authentication method (Telegram/WhatsApp).

### use_qr_terminal

Stores the environment variable flag `USE_QR_TERMINAL` if set during setup.
It specifies whether QR code in the terminal is the default authentication
method, instead of detecting GUI capability for displaying images.

### version_used

For internal use only. Stores version used for last successful execution. May
be used for debugging startup crash / hang regressions.

~/.config/nchat/ui.conf
-----------------------
This configuration file holds general user interface settings. Default content:

    attachment_indicator=📎
    attachment_open_command=
    away_status_indication=0
    auto_compose_command=
    auto_compose_enabled=0
    auto_compose_history_count=25
    auto_select_chat_timeout_sec=1
    call_command=
    chat_picker_sorted_alphabetically=0
    confirm_archiving=1
    confirm_deletion=1
    confirm_send_pasted_image=1
    desktop_notify_active_current=0
    desktop_notify_active_noncurrent=1
    desktop_notify_command=
    desktop_notify_connectivity=1
    desktop_notify_enabled=0
    desktop_notify_inactive=1
    downloadable_indicator=+
    edited_indicator=✎
    emoji_enabled=1
    emoji_width=auto
    entry_height=4
    failed_indicator=✗
    file_picker_command=
    file_picker_persist_dir=1
    help_enabled=1
    help_prefix_ctrl=^
    help_prefix_meta=M-
    home_fetch_all=0
    linefeed_on_enter=1
    link_open_command=
    list_enabled=1
    list_width=14
    listdialog_show_filter=1
    mark_read_any_chat=0
    mark_read_on_view=1
    mark_read_when_inactive=0
    message_edit_command=
    message_open_command=
    muted_indicate_unread=1
    muted_notify_unread=0
    muted_position_by_timestamp=1
    newsletter=1
    notify_every_unread=1
    online_status_share=1
    online_status_dynamic=1
    phone_number_indicator=
    pinned_indicator=⚲
    proxy_indicator=🔒
    read_indicator=✓
    reactions_enabled=1
    spell_check_command=
    status_broadcast=1
    status_enabled=1
    syncing_indicator=⇄
    tab_size=4
    terminal_bell_active=0
    terminal_bell_inactive=1
    terminal_title=
    top_enabled=1
    top_show_version=0
    transfer_send_caption=1
    typing_status_share=1
    undo_clear_input=1
    unread_indicator=*

### attachment_indicator

Specifies text to prefix attachment filenames in message view.

### attachment_open_command

Specifies a custom command to use for opening/viewing attachments. The
command shall include `%1` which will be replaced by the filename
to open. If not specified, the following default commands are used:

Linux: `xdg-open >/dev/null 2>&1 '%1' &`

macOS: `open '%1' &`

Note: Omit the trailing `&` for commands taking over the terminal, for
example `w3m -o confirm_qq=false '%1'` and `see '%1'`.

### away_status_indication

Specifies whether to indicate away status in the top bar while sharing away
status with other users. I.e. the status will read `Away` instead of `Online`
when the terminal is inactive (assuming `online_status_share=1` and
`online_status_dynamic=1`).


### auto_compose_command

Specifies a custom command to use to auto-compose message reply. The
command shall include `%1` which will be replaced by the path of a temporary
text file with message history. If not specified, nchat extracts its bundled
[compose](/src/compose) script to a temporary location and uses the following
default command:

    python3 '(tempdir)/compose' -c '%1'

Refer to [Auto-Compose](/doc/AUTOCOMPOSE.md) for details.

### auto_compose_enabled

Specifies whether to enable using auto-compose. The reason for not enabling
it by default is that the `compose` tool may use third-party services (if API
key is set up in the shell environment) that can incur costs.

### auto_compose_history_count

Specifies the maximum number of chat messages up to latest (or current
selected) to pass to the auto-compose tool.

### auto_select_chat_timeout_sec

Specifies a timeout after receiving previous history sync message (with
timestamp before the application went online) for automatically setting
current chat. If disabled (value 0) current chat will only be set upon
any user input, or receiving a message with timestamp after application
went online (connected to server).

### call_command

Specifies a custom command to use for starting a call using an external
tool. The command shall include `%1` which will be replaced by the phone
number of the contact. If not specified, the following default commands
are used:

Linux: `xdg-open >/dev/null 2>&1 'tel://%1' &`

macOS: `open 'tel://%1' &`

### chat_picker_sorted_alphabetically

Specifies whether the chat selection dialog (used when forwarding message)
should be sorted alphabetically. If not, its order follows the main chat
list order.

### confirm_archiving

Specifies whether to prompt the user for confirmation when archiving a chat.

### confirm_deletion

Specifies whether to prompt the user for confirmation when deleting a message
or a chat.

### confirm_send_pasted_image

Specifies whether to prompt the user for confirmation when pasting an image
to a chat.

### desktop_notify_active_current

Specifies whether new message in current chat shall trigger desktop
notification when nchat terminal window is active.

### desktop_notify_active_noncurrent

Specifies whether new message in non-current chat shall trigger desktop
notification when nchat terminal window is active.

### desktop_notify_command

Specifies a custom command to use for desktop notifications. The command may
include `%1` (will be replaced by `sender name` or `group name - sender name`)
and `%2` (will be replaced by `message text`) enclosed in single quotes (to
prevent shell injection). Default command used, if not specified:

Linux: `notify-send 'nchat' '%1: %2'`

macOS: `osascript -e 'display notification "%1: %2" with title "nchat"'`

### desktop_notify_connectivity

Specifies whether change of connectivity status (going offline or back online)
shall trigger desktop notification.

### desktop_notify_enabled

Specifies whether desktop notifications are permitted. Simply enabling this
parameter will not display notifications, unless other `desktop_notify_*`
parameters are enabled.

### desktop_notify_inactive

Specifies whether new message shall trigger desktop notification when nchat
terminal window is inactive.

### downloadable_indicator

Specifies text to suffix attachment filenames in message view for attachments
not yet downloaded. This is only shown for `attachment_prefetch` < 2.

### edited_indicator

Specifies text to suffix message header in message view for messages that have
been edited.

### emoji_enabled

Specifies whether to display emojis. Controlled by Ctrl-y in run-time.

### emoji_width

Specifies how the display width of emojis is determined. With `auto` nchat
measures at startup how the terminal draws a few emoji sequences, and lays out
emojis accordingly (for example emojis with variation selector, skin tones and
flags). With `off` the system's character widths are used, which may misalign
some emojis on some terminals.

### entry_height

Specifies height of text entry area.

### failed_indicator

Specifies text to suffix attachment filenames in message view for failed
downloads.

### file_picker_command

Specifies a command to use for file selection, in place of the internal file
selection dialog used when sending files. The command shall include `%1` (a
temporary file path) which the command should write its result to. Examples:

nnn: `nnn -p '%1'`

ranger: `ranger --choosefiles='%1'`

### file_picker_persist_dir

Specifies whether the file selection dialog shall persist the directory of
last selected file.

### help_enabled

Specifies whether to display help bar. Controlled by Ctrl-g in run-time.

### help_prefix_ctrl

Specifies the prefix used in the help bar for control key combinations,
i.e. `^` results in `^X` being displayed for Ctrl-X. Users on macOS may
prefer the Apple modifier symbol `⌃` here.

### help_prefix_meta

Specifies the prefix used in the help bar for meta / alt key combinations,
i.e. `M-` results in `M-/` being displayed for Alt-/. Users on macOS may
prefer the Apple modifier symbol `⌥` here. Other alternatives include
`A-` and `Alt-`.

Note that these prefixes are only cosmetic, the actual key bindings are
configured in `key.conf`.

### home_fetch_all

Specifies whether `home` button shall repeatedly fetch all chat history.

### linefeed_on_enter

Specifies if enter key press should be read as linefeed (LF `\12`).
Otherwise read as carriage return (CR `\15`). This setting is only
relevant if `key.conf` uses numerical key value for enter (LF `\12`,
CR `\15`). The key name `KEY_RETURN` always maps to the one in use.

### link_open_command

Specifies a custom command to use for opening/viewing links. The
command shall include `%1` which will be replaced by the url
to open. If not specified, the following default commands are used:

Linux: `xdg-open >/dev/null 2>&1 '%1' &`

macOS: `open '%1' &`

Note: Omit the trailing `&` for commands taking over the terminal, for
example `w3m -o confirm_qq=false '%1'` and `see '%1'`.

### list_enabled

Specifies whether to display chat list. Controlled by Ctrl-l in run-time.

### list_width

Specifies width of chat list.

### listdialog_show_filter

Specifies whether list dialogs should display the search filter input by user.

### mark_read_any_chat

Specifies whether nchat may mark messages as read before current chat has
been set (either through user activity or time elapsed since last old sync
message was received).

### mark_read_on_view

Specifies whether nchat should send message read receipts upon viewing. If
false nchat will only mark the messages read upon `next_page` (page down),
`end` (end) or upon sending a message/file in the chat.

### mark_read_when_inactive

Controls whether nchat marks messages in the current chat as read while the
terminal is inactive.

### message_edit_command

Specifies a custom command to use for external editor compose. If not
specified, nchat will use `EDITOR` environment variable if set, or
otherwise use `nano`.

### message_open_command

Specifies a custom command to use for opening/viewing message text part. If
not specified, nchat will use `PAGER` environment variable if set, or
otherwise use `less`.

### Reading selected messages aloud

To enable speech, bind `speak_msg` in `~/.config/nchat/key.conf`, for example
`react=\33\123` and `speak_msg=\33\163` to use Alt-S. This moves reactions
to Alt-Shift-S. Select a message and press the binding to read its platform,
sender, text, and supported attachment type. Press it again to stop playback.
Speech runs in the background; it does not replace the external message viewer.

macOS uses `say`; Linux uses `espeak-ng` or `espeak` when available. If neither
is found, a desktop notification recommends installing a speech engine. A
terminal notification is used when the desktop notification command is absent.
The feature uses Python 3 and includes half-second pauses around playback.
Attachment classification uses the metadata available to nchat; unknown
attachments are announced generically. Audio and video are not described as
images or documents. Speech contains private message text and is processed
locally by the selected command.

### muted_indicate_unread

Specifies whether chat list should indicate unread status `*` for muted chats.
This also determines whether the such chats are included in jump to unread.

### muted_notify_unread

Specifies whether to notify (terminal bell) new unread messages in muted chats.

### muted_position_by_timestamp

Specifies whether chat list position of muted chats should reflect the time of
their last received/sent message. Otherwise muted chats are listed last.

### newsletter

Specifies (WhatsApp) Channels / `*@newsletter` chat level of visibility:

    0 = hidden
    1 = visible  <- default

### notify_every_unread

Specifies whether to notify upon receiving more messages in an unread chat.

### online_status_share

Share online status with other users.
Note: Disabling this stops updates on other users online/typing status for
WhatsApp.

### online_status_dynamic

Dynamically update online status based on terminal active state.
Note: Enabling this stops updates on other users online/typing status for
WhatsApp when the terminal is not active.

### phone_number_indicator

Specifies status bar text to indicate phone number of the current chat is
available. This field may contain `%1` which will be replaced with the actual
phone number of the contact. Other examples: `🎧`

### pinned_indicator

Specifies text to suffix message header in message view for messages that have
been pinned.

### proxy_indicator

Specifies top bar text to indicate proxy is enabled.

### read_indicator

Specifies text to indicate a message has been read by the receiver.

### reactions_enabled

Specifies whether to display reactions.

### spell_check_command

Specifies a custom command to use for spell checking composed messages. If not
specified, nchat checks if `aspell` or `ispell` is available on the system (in
that order), and uses the first found.

### status_broadcast

Specifies (WhatsApp) Status Updates chat level of visibility:

    0 = hidden
    1 = visible and muted  <- default
    2 = visible

### status_enabled

Specifies whether to display status bar.

### syncing_indicator

Specifies text to suffix attachment filenames in message view for downloads
in progress.

### tab_size

Specifies number of spaces to insert when user inputs a tab character.

### terminal_bell_active

Specifies whether new message shall trigger terminal bell when nchat terminal
window is active.

### terminal_bell_inactive

Specifies whether new message shall trigger terminal bell when nchat terminal
window is inactive.

### terminal_title

Specifies custom terminal title, ex: `terminal_title=nchat - telegram`.

### top_enabled

Specifies whether to display top bar. Controlled by Ctrl-p in run-time.

### top_show_version

Specifies whether to display nchat version in top bar.

### transfer_send_caption

Specifies if entered text should be sent as caption when transferring a file.

### typing_status_share

Specifies whether to share typing status with other user(s) in the
conversation.

### undo_clear_input

Specifies whether undoing clearing of input buffer (by pressing ctrl-c again)
is enabled.

### unread_indicator

Specifies the character to suffix chats with unread messages in the chat list.

~/.config/nchat/key.conf
------------------------
This configuration file holds user interface key bindings. Default content:

    archive_chat=\33\141
    auto_compose=\33\151
    backspace=KEY_BACKSPACE
    backspace_alt=KEY_ALT_BACKSPACE
    backward_kill_word=\33\177
    backward_word=\33\133\61\73\63\104,\33\142,\33\133\61\73\71\104,\33\33\133\104,\33\33\117\104
    begin_line=KEY_CTRLA
    cancel=KEY_CTRLC
    clear=KEY_CTRLC
    copy=\33\143
    cut=\33\170
    decrease_list_width=\33\54
    delete=KEY_DC
    delete_chat=\33\144
    delete_line_after_cursor=KEY_CTRLK
    delete_line_before_cursor=KEY_CTRLU
    delete_msg=KEY_CTRLD
    down=KEY_DOWN
    edit_msg=KEY_CTRLZ
    end=KEY_END
    end_line=KEY_CTRLE
    ext_call=\33\164
    ext_edit=\33\145
    find=\33\57
    find_next=\33\77
    forward_msg=\33\162
    forward_word=\33\133\61\73\63\103,\33\146,\33\133\61\73\71\103,\33\33\133\103,\33\33\117\103
    goto_chat=KEY_CTRLN
    home=KEY_HOME
    increase_list_width=\33\56
    jump_pinned=KEY_CTRLP
    jump_quoted=\33\161
    kill_word=\33\133\63\73\63\176,\33\50,\33\33\133\63\176
    left=KEY_LEFT
    linebreak=KEY_RETURN
    next_chat=KEY_TAB
    next_page=KEY_NPAGE
    ok=KEY_RETURN
    open=KEY_CTRLV
    open_link=KEY_CTRLW
    open_msg=\33\167
    speak_msg=KEY_NONE
    other_commands_help=KEY_CTRLO
    paste=\33\166
    pin=\33\160
    prev_chat=KEY_BTAB
    prev_page=KEY_PPAGE
    quit=KEY_CTRLQ
    react=\33\163
    right=KEY_RIGHT
    save=KEY_CTRLR
    select_contact=\33\156
    select_emoji=KEY_CTRLS
    select_mention=\33\62
    send_msg=KEY_CTRLX
    spell=\33\44
    tab=\33\11
    terminal_focus_in=KEY_FOCUS_IN
    terminal_focus_out=KEY_FOCUS_OUT
    terminal_resize=KEY_RESIZE
    toggle_emoji=KEY_CTRLY
    toggle_help=KEY_CTRLG
    toggle_list=KEY_CTRLL
    toggle_top=KEY_NONE
    transfer=KEY_CTRLT
    unread_chat=KEY_CTRLF
    up=KEY_UP

The key bindings may be specified in the following formats:
- Ncurses macro (ex: `KEY_CTRLK`)
- Hex key code (ex: `0x22e`)
- Octal key code sequence (ex: `\033\177`)
- Comma-separated list of octal key code sequences, for binding a function to
  the different sequences sent by different terminals
  (ex: `\33\133\61\73\63\104,\33\142`)
- Plain-text single-char ASCII (ex: `r`)
- Disable key binding (`KEY_NONE`)

To determine the key code sequence for a key, one can run nchat in key code
dump mode `nchat -k` which will output the octal code, and ncurses macro name
(if present). For keys recognized by ncurses, the terminal key code sequence
is also shown in parentheses, ex: `\4001050 (\33\133\61\73\63\104)`. Prefer
using the sequence in parentheses when present, as the octal code preceding
it (ex: `\4001050`) varies between terminals and ncurses versions.

~/.config/nchat/color.conf
--------------------------
This configuration file holds user interface color settings. Default content:

    default_color_bg=
    default_color_fg=
    dialog_attr=
    dialog_attr_selected=reverse
    dialog_color_bg=
    dialog_color_fg=
    dialog_color_selected_bg=
    dialog_color_selected_fg=
    entry_attr=
    entry_color_bg=
    entry_color_fg=
    help_attr=reverse
    help_color_bg=black
    help_color_fg=white
    history_name_attr=bold
    history_name_attr_selected=reverse
    history_name_color_selected_bg=
    history_name_color_selected_fg=
    history_name_recv_color_bg=
    history_name_recv_color_fg=
    history_name_recv_group_color_bg=
    history_name_recv_group_color_fg=
    history_name_sent_color_bg=
    history_name_sent_color_fg=gray
    history_text_attachment_color_bg=
    history_text_attachment_color_fg=gray
    history_text_attr=
    history_text_attr_selected=reverse
    history_text_color_selected_bg=
    history_text_color_selected_fg=
    history_text_quoted_color_bg=
    history_text_quoted_color_fg=gray
    history_text_reaction_color_bg=
    history_text_reaction_color_fg=gray
    history_text_recv_color_bg=
    history_text_recv_color_fg=
    history_text_recv_group_color_bg=
    history_text_recv_group_color_fg=
    history_text_sent_color_bg=
    history_text_sent_color_fg=gray
    list_attr=
    list_attr_selected=reverse
    list_color_bg=
    list_color_fg=
    list_color_selected_bg=
    list_color_selected_fg=
    list_color_unread_bg=
    list_color_unread_fg=
    listborder_attr=
    listborder_color_bg=
    listborder_color_fg=
    status_attr=reverse
    status_color_bg=
    status_color_fg=
    top_attr=reverse
    top_color_bg=
    top_color_fg=

Supported text attributes `_attr` (defaults to `normal` if not specified):

    normal
    underline
    reverse
    bold
    italic

Supported text background `_bg` and foreground `_fg` colors:

    black
    red
    green
    yellow
    blue
    magenta
    cyan
    white
    gray
    bright_black (same as gray)
    bright_red
    bright_green
    bright_yellow
    bright_blue
    bright_magenta
    bright_cyan
    bright_white

Custom colors may be specified using hex RGB code, for example `0xff8937`.

The `history_name_recv_group_color` and `history_text_recv_group_color`
parameters also supports the special value `usercolor`. When set, nchat will
determine which color to use for a user, based on a hash of their user id
used to pick a color from the list in `~/.config/nchat/usercolor.conf`.

The `list_color_selected`, `dialog_color_selected`, `history_name_color_selected`
and `history_text_color_selected` parameters allow specifying explicit colors
for the currently selected item, instead of (or in addition to) the
corresponding `_attr_selected` attribute. When left empty (default), only the
attribute styling is applied, preserving previous behavior.

Themes
------
nchat comes with a set of bundled color themes, which can be installed using
`nchat --theme`. Without a theme name it presents a list of available themes
to select from:

    nchat --theme

A theme may also be specified directly, for example:

    nchat --theme pastel-blue

Available themes:

    default
    ayu-dark
    basic-color
    catppuccin-mocha
    dracula
    espresso
    gruvbox-dark
    gruvbox-dark-hard
    pastel-blue
    purple-light
    solarized-dark-hc
    tokyo-night
    tomorrow-night
    zenbones-dark
    zenburned

The theme is written to `~/.config/nchat/color.conf` and
`~/.config/nchat/usercolor.conf`, overwriting any existing files. Themes cannot
be installed while nchat is running, as it saves its color configuration on
exit.

See the [Themes wiki-page](https://github.com/d99kris/nchat/wiki/Themes) for
example screenshots. The theme files are available in the source package
under the `themes` directory and also listed in `themes/index.txt`.

### Generating theme from iTerm2-Color-Schemes

To generate nchat themes based on
[iTerm2 Color Schemes](https://github.com/mbadolato/iTerm2-Color-Schemes)
refer to [Generating nchat themes from iTerm2 Color Schemes](/themes/templates/iterm2-color-schemes/README.md).

General
-------
Deleting a configuration entry line (while nchat is not running) and starting
nchat will populate the configuration file with the default entry.

Configuration files are rewritten when nchat exits. If a file has been
modified externally while nchat is running, it is left untouched, and any
settings changed in the user interface during that session are discarded.


Protocol-Specific Configuration
===============================

The following configuration files (listed with current default values) can be
used to configure nchat.

~/.config/nchat/profiles/Telegram_+nnnnn/telegram.conf
------------------------------------------------------
This configuration file holds protocol-specific settings for Telegram. Default
content:

    local_key=
    markdown_enabled=1
    markdown_version=1
    profile_display_name=

### local_key

For internal use by nchat only.

### markdown_enabled

Specifies whether to enable Markdown <-> text conversion for text messages
(default enabled).

### markdown_version

Specifies which Telegram Markdown version to use (default 1).

### profile_display_name

Specifies an optional short/display name in the status bar when using nchat
with multiple profiles. The default profile name is `Telegram` or
`Telegram_+nnnnn` (when more than one Telegram profile is set up) if this
setting is not specified.

~/.config/nchat/profiles/WhatsAppMd_+nnnnn/whatsappmd.conf
----------------------------------------------------------
This configuration file holds protocol-specific settings for WhatsApp. Default
content:

    profile_display_name=

### profile_display_name

Specifies an optional short/display name in the status bar when using nchat
with multiple profiles. The default profile name is `WhatsAppMd` or
`WhatsAppMd_+nnnnn` (when more than one WhatsAppMd profile is set up) if this
setting is not specified.

~/.config/nchat/profiles/Signal_+nnnnn/signal.conf
----------------------------------------------------------
This configuration file holds protocol-specific settings for Signal. Default
content:

    profile_display_name=

### profile_display_name

Specifies an optional short/display name in the status bar when using nchat
with multiple profiles. The default profile name is `Signal` or
`Signal_+nnnnn` (when more than one Signal profile is set up) if this
setting is not specified.


FAQ
===

### 1. Alt/Opt-keyboard shortcuts are not working?

All Alt/Opt-keyboard shortcuts can also be entered by pressing (and releasing)
`Esc` followed by the key, for example `Esc` then `e` for `Alt-e`, or `Esc`
then `Left` for `Alt-Left`. This works in any terminal, and is useful when
the Alt/Opt-key is not available, for example when the terminal or window
manager uses it for its own shortcuts, or for typing special characters.

To use the Alt/Opt-key, the terminal needs to send escape-prefixed keys for
it. For macOS Terminal ensure that the Terminal profile keyboard setting
"Use Option as Meta key" is enabled. For iTerm2 set the profile keys setting
"Left Option key" to "Esc+". For xterm nchat automatically requests this mode.
For other Linux terminals, if needed, ensure the terminal is configured with
[meta to send escape](https://askubuntu.com/questions/442644/how-to-make-xterm-to-send-the-alt-key-to-emacs-as-meta).

If issues are still encountered, please use `nchat -k` (keydump mode) to
determine the key code sequences and modify `~/.config/nchat/key.conf`
accordingly.

### 2. Send messages with Enter key?

To simply send on Enter key press and skip message compose with linebreaks,
one can just set `send_msg=KEY_RETURN` in `~/.config/nchat/key.conf`.

To also be able to compose messages with linebreaks using Alt/Opt-Enter, edit
`~/.config/nchat/ui.conf` and set `linefeed_on_enter=0`. And in
`~/.config/nchat/key.conf` set `linebreak=\33\15`.

### 3. Custom colors are not shown when running nchat in tmux?

Please try to run nchat with a TERM supporting custom colors, e.g:

    TERM=xterm-256color nchat

### 4. Sent messages are not visible?

For terminals with eight colors (or more) the default color theme displays
sent messages in gray (shaded). Some terminals may wrongly report supporting
more colors than two, or the terminal may be set up with gray mapped to black.
In this case sent / own messages may appear invisible. To avoid nchat using
gray one can edit `~/.config/nchat/color.conf` and remove occurances of `gray`.

### 5. How to use Telegram and WhatsApp concurrently or switch between them?

The **recommended** method is to set up nchat with one config directory per
protocol/phone number, and run each instance in separate terminal windows/tabs.
To simplify such usage one can set up aliases, for example:

    alias telegram='nchat -d ~/.config/nchat-telegram'
    alias whatsapp='nchat -d ~/.config/nchat-whatsapp'

Then use regular setup for them (separately), for example:

    telegram -s
    whatsapp -s

The **alternative** method is to set up multiple protocol accounts in a single
nchat config directory. For each protocol/phone nubmer, run setup mode and exit
after initial sync:

    nchat -s

### 6. How to set up Telegram / WhatsApp without scanning a QR code?

When setting up a Telegram or WhatsApp account, select `Login code` (Telegram)
or `Pairing code` (WhatsApp) as authentication method. Optionally
one can make it the default option by setting env var `USE_PAIRING_CODE=1`.

### 7. No QR code is shown when setting up Telegram / WhatsApp / Signal?

If `QR code in image viewer` does not open any image viewer, the file can
be manually opened (path is shown during setup), or one can configure a custom
image viewer with `qr_open_command` in `app.conf`. Alternatively use the
`QR code in terminal` method which displays the QR code directly in the
terminal. Optionally one can make terminal the default option by setting env
var `USE_QR_TERMINAL=1`.

### 8. Build fails with `c++: fatal error: Killed signal terminated program cc1plus`?

This often means that OOM killer has terminated the compilation due to the
system running out of free RAM.

If the system has **less than 4 GB RAM**, please refer to
[Building on Low Memory Systems](/doc/LOWMEMORY.md).

If the system has **4 GB RAM or more**, the problem can occur if parallelism
is set too high, which is likely to be encountered when installing from the
Arch Linux AUR package. A workaround for the AUR package is to manually
restrict max number of parallel jobs to `available RAM in GB` divided by 4.
For example a system with 8 GB would then need to use max 8 / 4 = 2 jobs:

    CMAKE_BUILD_PARALLEL_LEVEL=2 yay -S nchat

Alternatively one can [Build from Source](#build-from-source) using the
`make.sh` script, which sets parallel job count based on the system
capabilities.

### 9. Terminal transparency is not working?

If on Linux, try removing any custom default background set up, i.e. set
`default_color_bg=` in `~/.config/nchat/color.conf`.

### 10. Country flags are not listed in the emoji picker?

Country flags are only listed in the emoji picker (`Ctrl-s`) on terminals that
draw multi-character emojis as a single glyph, for example kitty, Ghostty,
iTerm2, WezTerm, Konsole and Windows Terminal. Other terminals either draw
text following a flag misaligned by one column (macOS Terminal) or do not
draw flags at all (e.g. Alacritty, GNOME Terminal), so flags are not listed
there. Received flags are still displayed, and a flag can be entered by
typing its name, e.g. `:flag_sweden:`, and pressing `Ctrl-y` twice.


Project Scope
=============
nchat is feature-complete and in maintenance mode. It is not intended to be a
full-featured client on par with official Telegram / WhatsApp / Signal
clients, but rather a light-weight client providing essential functionality
suitable for the terminal. See [Project Scope](/doc/SCOPE.md) for further
details.


Contributions
=============
Please refer to [Project Scope](/doc/SCOPE.md),
[Contributing Guidelines](/doc/CONTRIBUTING.md) and
[Design Notes](/doc/DESIGN.md).


Alternatives
============
Terminal-based Telegram clients:

- [tg](https://github.com/paul-nameless/tg)
- [tgt](https://github.com/FedericoBruzzone/tgt)

Terminal-based WhatsApp clients:

- [whatscli](https://github.com/normen/whatscli)

Terminal-based Signal clients:

- [gurk-rs](https://github.com/boxdot/gurk-rs)


Technical Details
=================

Custom API Id / Hash
--------------------
nchat uses its own Telegram API id and hash by default. To use custom id/hash,
obtained from [https://my.telegram.org/](https://my.telegram.org/) one may set
environment variables `TG_APIID` and `TG_APIHASH` when setting up a new Telegram
account. Example (below values must be changed to valid api id/hash):

    TG_APIID="123456" TG_APIHASH="aaeaeab342aaa23423" nchat -s

Third-party Libraries
---------------------
nchat is primarily implemented in C++ with some parts in Go. Its source tree
includes the source code of the following third-party libraries:

- [apathy](https://github.com/dlecocq/apathy) -
  Copyright 2013 Dan Lecocq -
  [MIT License](/lib/ncutil/ext/apathy/LICENSE)

- [cereal](https://github.com/USCiLab/cereal) -
  Copyright 2013 Randolph Voorhies, Shane Grant -
  [BSD-3 License](/lib/ncutil/ext/cereal/LICENSE)

- [clip](https://github.com/dacap/clip) -
  Copyright 2015 David Capello -
  [MIT License](/lib/ncutil/ext/clip/LICENSE.txt)

- [QR-Code-generator](https://github.com/nayuki/QR-Code-generator) -
  Copyright 2022 Project Nayuki -
  [MIT License](/lib/ncutil/ext/QR-Code-generator/Readme.markdown)

- [mautrix-signal](https://github.com/mautrix/signal) -
  Copyright 2020 Tulir Asokan -
  [AGPL License](/lib/sgchat/go/ext/signal/LICENSE)

- [stb](https://github.com/nothings/stb) -
  Copyright 2017 Sean Barrett -
  [MIT License](/lib/ncutil/ext/stb/LICENSE)

- [sqlite_modern_cpp](https://github.com/SqliteModernCpp/sqlite_modern_cpp) -
  Copyright 2017 aminroosta -
  [MIT License](/lib/ncutil/ext/sqlite_modern_cpp/License.txt)

- [tdlib](https://github.com/tdlib/td) -
  Copyright 2014 Aliaksei Levin, Arseny Smirnov -
  [Boost License](/lib/tgchat/ext/td/LICENSE_1_0.txt)

- [whatsmeow](https://github.com/tulir/whatsmeow) -
  Copyright 2022 Tulir Asokan -
  [MPL License](/lib/wmchat/go/ext/whatsmeow/LICENSE)

Binaries are distributed with a combined THIRD_PARTY_LICENSES file.

The [tdlib](https://github.com/tdlib/td),
[whatsmeow](https://github.com/tulir/whatsmeow) and
[signal](https://github.com/mautrix/signal)
libraries are actively
developed and need to be updated and integrated into nchat on a regular
basis by nchat maintainer(s). To facilitate this there are scripts available
to update to latest (or a specific) version of these libraries. Example usages:

    ./utils/tdlib-update 8517026

    ./utils/whatsmeow-update 7aedaa1

    ./utils/signal-update 93da772


License
=======
Source is distributed under the [MIT license](/LICENSE).

Binaries are distributed under the [GNU AGPL v3 license](/LICENSE.AGPL-3.0),
or the [GNU GPL v3 license](/LICENSE.GPL-3.0) if Signal support is disabled.


Keywords
========
command line, console-based, linux, macos, chat client, ncurses, telegram,
terminal-based, tui.
