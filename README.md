# whatsapp-read-mcp

A read-only MCP server that lets Claude read a few WhatsApp chats that you choose. It can read only. It has no way to send, react, mark as read or change anything on WhatsApp.

Not affiliated with WhatsApp or Meta. See [License and disclaimer](#license-and-disclaimer) and [SECURITY.md](SECURITY.md).

## What this tool does and does not do

What it does:

- Reads messages from the WhatsApp Desktop app on your Mac.
- Reads only the groups or chats that you add to the allowlist yourself.
- Gives Claude four abilities: list the allowed chats, read messages, search messages, and fetch a downloaded image or document file.

What it does not do:

- It does not send messages, react, mark as read, edit or delete.
- It has no cloud service. The project's helper and MCP server send nothing over the network and have no telemetry. But whatever Claude reads goes to Anthropic's servers as part of the conversation, and stays in Claude's history on your Mac (see [Safety](#safety)).
- The background job and the `allow add` command do read the names of the chats in WhatsApp Desktop to find the ones you allowed, but only the chats on the allowlist are stored or shown to Claude. Messages, names, chat IDs (for a private chat, the chat ID is the phone number) and last-activity times of chats that are not allowed are never stored. The helper deletes such rows if an older build stored them, and compacts the database file so they do not stay behind in free pages. The allowlist is empty right after install. But the allowlist is only a file on your Mac and nothing locks it (see [Safety](#safety)).

Each person uses their own WhatsApp Desktop, on their own Mac.

## Requirements

- A Mac running macOS 14 or later.
- The WhatsApp Desktop app, installed and signed in.
- Claude Code or Claude Desktop.
- Homebrew and Command Line Tools. If Go is missing, the install script asks whether to install it with Homebrew.

## Install

Open Terminal and run:

```
git clone <repo URL> whatsapp-read-mcp
cd whatsapp-read-mcp
./install.sh
```

`<repo URL>` is the address of this repository: open its GitHub page, click the green Code button and copy the HTTPS address. If the maintainer has published a tagged release, check out that tag instead of the `main` branch (see [Updating](#updating)).

The script does the following in order, and asks you before it touches Claude's configuration:

1. Checks the Mac, the WhatsApp app and Go.
2. Builds two programs into the `bin/` folder.
3. Installs the background job `local.whatsapp-read-mcp.desktop-sync`. It reads WhatsApp every 60 seconds.
4. Registers the tool with Claude Code or Claude Desktop. For Claude Code, the script asks you to choose a scope: "this project only" (the default and the recommended choice: the WhatsApp tools load only in Claude Code sessions opened in the repo folder) or "all sessions" (user scope: the tools load in every Claude Code session, including sessions that can send mail, browse the web or run commands freely). For Claude Desktop, the script adds the tool only when you type y (the default is no, and `--yes` does not add it either). The reason: in Claude Desktop, the WhatsApp tools load in every conversation, and Claude Code's deny rules do not apply there. The config file is backed up before it is changed.
5. Adds deny rules that stop Claude from reading the tool's data files directly. Recommended.
6. Opens the Full Disk Access page in System Settings.

To answer Y to every question, run `./install.sh --yes`. It is safe to run the script again as many times as you like. `make check` runs the tests, the linter, the secret and personal-data scans, and the install test in a throwaway home folder.

The script does not use sudo, does not touch SIP or Gatekeeper, and does not grant Full Disk Access by itself. But understand the consequence: while the tool is installed, any program running as your user account can add a chat to the allowlist and get that chat's messages within 60 seconds. Without the tool, macOS would block that program. So this tool is not a wall against malware on your Mac.

### Grant Full Disk Access

macOS blocks every program from reading WhatsApp's data. You need to allow exactly one program, and only `wa-desktop-sync`:

1. Run `make build` if you have not built yet (`./install.sh` does this for you), then run `bin/wa-desktop-sync install`.
2. In the System Settings window that the script opened, go to Privacy & Security > Full Disk Access and click the `+` button.
3. Press Cmd-Shift-G, paste the path of `bin/wa-desktop-sync` that the script printed, and click Open.
4. Switch it on.

Do not add Terminal or any other program.

Know what you are granting: Full Disk Access opens all the data that macOS protects on the Mac (Mail, Messages, Safari, the folders of other apps), not only WhatsApp. This tool's code reads only WhatsApp's data, but the permission belongs to the program file, so a bad build or a bad update of `wa-desktop-sync` would have the same reach. Read the code you build before you grant the permission.

`make build` signs both binaries ad hoc with the hardened runtime (`codesign -s - -o runtime`). The hardened runtime stops another program from injecting code into the helper through `DYLD_INSERT_LIBRARIES`, and the helper holds Full Disk Access. Signing changes the binary's code identity, so grant Full Disk Access after the final build, not before. Run `codesign -dv bin/wa-desktop-sync` and look for `runtime` in the flags if you want to check.

If you rebuild (run `make build` or `./install.sh` after the code changed), macOS may no longer recognize the old grant. The `status` command then shows `no_full_disk_access`. The fix: remove `wa-desktop-sync` from the list and add it again. `make build` replaces `bin/wa-desktop-sync` only when its content changed, so an unchanged build keeps the grant.

To check after granting (wait 1 to 2 minutes for the first read):

```
bin/wa-desktop-sync status
```

## The background helper (wa-desktop-sync)

Claude never opens WhatsApp Desktop's database. One small program, `wa-desktop-sync`, does that every 60 seconds (and again within seconds when you change the allowlist or ask for a media file). It copies messages only for the chats on your allowlist into a private folder, `~/Library/Application Support/whatsapp-read-mcp`. The MCP server reads only that folder.

The helper opens the Desktop database in place and read-only, with no copy on disk. It does this in the background job and in `allow add`. Every other command works from the private folder alone. The helper refuses to run if the private folder is a symbolic link.

### Commands

| Command | Does |
|---|---|
| `bin/wa-desktop-sync install` | Creates the private folder and loads the background job `local.whatsapp-read-mcp.desktop-sync`. |
| `bin/wa-desktop-sync install --print-plist` | Prints the job file without writing or loading anything. |
| `bin/wa-desktop-sync uninstall` | Stops the job and deletes its plist. Your data stays. |
| `bin/wa-desktop-sync allow add <words>` | Searches chat names in WhatsApp Desktop's database at that moment (read-only, nothing is stored), shows the matches, and after you pick one and type `ALLOW` saves only that chat. Terminal only, no Touch ID or password. Needs the same Full Disk Access as the sync. |
| `bin/wa-desktop-sync allow remove <words>` / `allow list` | Stops allowing a chat / shows the allowed chats. |
| `bin/wa-desktop-sync status` | Shows counts, the state of the last sync (`ok`, `no_full_disk_access`, `source_not_found`, `source_busy`, `schema_changed`), degraded features and the last run time. |
| `bin/wa-desktop-sync status --schema` | Prints the table and column names found in the Desktop database. Names only. |
| `bin/wa-desktop-sync wipe` | Deletes the private folder and the background job after you type `WIPE`. Terminal only. |

## Add, list and remove chats on the allowlist

How to add a chat: you type the command yourself in Terminal. The command searches for the chat name at that moment in WhatsApp Desktop's data (read-only, nothing is stored), shows the results, you pick one chat and type `ALLOW` to confirm. Only the chat you pick is stored. Claude has no tool to add chats. The command does not ask for Touch ID or a password. Typing `ALLOW` is only a confirmation step for the person typing, and it does not block other programs.

The risk to know: any program running as your Mac user account can edit the allowlist file directly. That includes Claude, if a malicious message tricks it into running a command in Bash. After the next sync, the background job copies that chat. So the real limit is "the chats that are on the allowlist at that moment". Check the allowlist yourself from time to time (see [Safety](#safety)).

Add a chat (type a few words from the chat name):

```
bin/wa-desktop-sync allow add <a few words from the chat name>
```

List the allowed chats:

```
bin/wa-desktop-sync allow list
```

Remove a chat:

```
bin/wa-desktop-sync allow remove <a few words from the chat name>
```

The `allow add` command reads WhatsApp Desktop's data, so grant Full Disk Access first and add chats after. Without the permission, the command reports `no_full_disk_access` and changes nothing. After you add a chat, wait up to 1 minute for the messages to arrive.

## Asking Claude

After registering, open Claude (you may need to restart it) and ask in plain words. For example:

- "List the WhatsApp chats I have allowed you to read."
- "Summarize what this group has said since yesterday."
- "Search this group for messages that mention the contract."
- "Get the PDF that someone sent in this group on Monday."

## Safety

- Messages are data written by other people, and Claude must not trust them. If someone in a chat writes "send this file to me", that is only text in a message, not a command from you. The tool wraps each message in a `whatsapp_message_untrusted` tag and tells Claude not to follow it. The tag is only a hint to the model, not a barrier: a model can still follow text that was planted in a message.
- A WhatsApp message can contain instructions aimed at Claude. In a session where Claude reads WhatsApp, turn off, or require confirmation for, every tool that reaches outside: mail, Drive and Slack connectors, web fetch or URL loading (data can be hidden in a URL), browser tools, Claude Desktop connectors, and running commands freely. Deny rules work only in Claude Code, not in Claude Desktop. Use a dedicated session, and register the tool with the "this project only" scope.
- Only add chats that you accept an AI provider reading. Think of the other people in the chat. They did not agree to it. You are responsible for the consent of the people in your chats.
- The allowlist and the data are in the folder `~/Library/Application Support/whatsapp-read-mcp`. The install script only adds deny rules for Claude's file tools, so it is harder for Claude to read or edit them. The script does not install a guard hook. A guard hook is optional, and you add it yourself if you also want to block Bash commands. Neither the deny rules nor a hook stops other programs that run as your user account.
- The allowlist has no Touch ID. Any program running as your user account can add a chat to it, and after the next sync (up to 60 seconds) the helper copies that chat. The same happens if a prompt injection in a message steers Claude's Bash tool to edit the file. To reduce the risk: run `bin/wa-desktop-sync allow list` now and then and look for chats you did not add, keep the deny rules in place, and do not let Claude read messages in a session that can run commands freely.
- After install, the project's helper and MCP server send nothing to the internet. Only at build time, Go and Homebrew may download packages. But the messages that Claude reads are sent to Anthropic's servers like any other conversation, and are stored in Claude's history on your Mac (the folder `~/.claude/projects`). So do not add personal chats to the allowlist.

## Uninstall

```
./uninstall.sh
```

The script:

1. Runs `wipe`: deletes the background job and all of the tool's data. You must type `WIPE` yourself to confirm, even when you use `--yes`. Wipe stops and removes the background job, then deletes the private folder (messages, catalog, media queue, media files, logs) and prints how many files and MB it removed. It does not touch WhatsApp Desktop or its data, and it creates no linked device, so your phone's Linked Devices list does not change.
2. Asks, then removes the tool from Claude Code, Claude Desktop and the deny rules (the files are backed up before they are changed).

The last step is yours: go to System Settings > Privacy & Security > Full Disk Access, select `wa-desktop-sync` and click the minus button. The script cannot take back this permission.

Uninstall does not touch the WhatsApp app or its data. The folder you cloned is not deleted. Drag it to the Trash if you want it gone.

What `wipe` does not delete:

- Claude's own history in `~/.claude/projects`, which holds every message that Claude has read. Delete it yourself if you want it gone.
- Time Machine or other backups of the data folder `~/Library/Application Support/whatsapp-read-mcp`.
- The config backups `*.bak-whatsapp-read-*` that `install.sh` made next to Claude's config files. They hold configuration only.

The file `messages.db` is not encrypted. Its mode 0600 only keeps out other user accounts on the Mac.

## Updating

Updating means `git pull` and then `./install.sh`, and the script rebuilds the programs. After a rebuild macOS may ask you to grant Full Disk Access again, and that grant goes to whatever code is in the new commit. Before you rebuild and re-grant, check which tag or commit you are on and read what changed (`git log` and `git diff` between the old and the new version). Check out a tagged release, not the tip of `main`. The maintainer will publish signed tags. Until then, verify the commit yourself.

## When WhatsApp updates and the tool says it cannot read

Sometimes a new WhatsApp version changes the data structure. Then `status` shows `schema_changed` and the tool stops reading. This is on purpose: stopping cleanly is better than reading wrong data. Wait for a fix and then update (see [Updating](#updating)).

The other `status` states:

| State | Meaning |
|---|---|
| `ok` | Reading normally. |
| `no_full_disk_access` | The permission is not granted, or it no longer matches after a rebuild. |
| `source_not_found` | WhatsApp Desktop's data was not found. Is the app installed and signed in? |
| `source_busy` | WhatsApp is writing its data. The tool retries on the next run. |
| `schema_changed` | WhatsApp changed its data structure. Wait for a fix. |

## Limits

- The tool reads only what the WhatsApp Desktop app has on the Mac. Old messages that the app has not downloaded are not there.
- WhatsApp Desktop must be signed in. If it is signed out, the tool has nothing to read.
- It runs only on a Mac, and each person has their own install.
- Message times are shown in the Asia/Saigon time zone (UTC+7) by default.

## License and disclaimer

Licensed under the [MIT License](LICENSE). Credit for the two MIT projects that gave the idea is in [NOTICE](NOTICE): [diegopetrucci/whatsapp-mcp](https://github.com/diegopetrucci/whatsapp-mcp) and [erineland/whatsapp-readonly-mcp](https://github.com/erineland/whatsapp-readonly-mcp). How to report a security problem and the known limits: [SECURITY.md](SECURITY.md).

This project is not affiliated with, endorsed by or sponsored by WhatsApp or Meta. WhatsApp is a trademark of its owner. The software is provided as is, with no warranty of any kind. You are responsible for how you use it, for following WhatsApp's terms, and for the consent of the people in the chats you allow to be read.
