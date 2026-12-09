# whatsapp-read-mcp

A read-only MCP server that lets Claude Code read WhatsApp chats you put on an allowlist. It has no way to send, react, mark as read or change anything on WhatsApp.

Technical reference in English. The main README is in Vietnamese: `README.md`. Install with `./install.sh`; remove with `./uninstall.sh`. `make check` runs the tests, the linter, the secret and personal-data scans, and the install test in a throwaway home folder. The time zone of message times is fixed to Asia/Saigon (UTC+7) by default.

Not affiliated with WhatsApp or Meta. See [Disclaimer](#disclaimer) and [SECURITY.md](SECURITY.md).

## Getting the code

Clone this repository from the URL on its GitHub page (the green Code button), then run `./install.sh` inside the clone. Use a tagged release when the maintainer has published one (see [Updating](#updating)).

## The background helper (wa-desktop-sync)

Claude never opens WhatsApp Desktop's database. One small program, `wa-desktop-sync`, does that every 60 seconds (and again within seconds when you change the allowlist or ask for a media file). It copies messages only for the chats on your allowlist into a private folder, `~/Library/Application Support/whatsapp-read-mcp`. The MCP server reads only that folder. The background job and `allow add` do read the names of the chats in WhatsApp Desktop to find the allowlisted ones, but only the allowlisted chats are stored or shown to Claude. Names, chat IDs and last-activity times of chats that are not on the allowlist are never stored. The helper deletes such rows if an older build stored them, and compacts the database file so they do not stay behind in free pages.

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

The helper opens the Desktop database in place and read-only, with no copy on disk. It does this in the background job and in `allow add`. Every other command works from the private folder alone.

The helper refuses to run if the private folder is a symbolic link.

### Full Disk Access

macOS protects WhatsApp's data. Grant access to this one binary only, and only to `wa-desktop-sync`:

1. Run `make build`.
2. Open System Settings > Privacy & Security > Full Disk Access and click "+".
3. Press Cmd-Shift-G, paste the full path of `bin/wa-desktop-sync` in your clone of this repo, click Open, and switch it on.
4. Run `bin/wa-desktop-sync install`.

Do not add Terminal or any other program.

Know what you grant: Full Disk Access opens all protected data on the Mac, not only WhatsApp. That includes Mail, Messages, Safari and the folders of other apps. This code reads only WhatsApp's database, but the grant belongs to the binary, so a bad build or a bad update of `wa-desktop-sync` would have the same reach. Read what you build before you grant it.

`make build` signs both binaries ad hoc with the hardened runtime (`codesign -s - -o runtime`). The hardened runtime stops another program from injecting code into the helper through `DYLD_INSERT_LIBRARIES`, and the helper holds Full Disk Access. Signing changes the binary's code identity, so grant Full Disk Access after the final build, not before. Run `codesign -dv bin/wa-desktop-sync` and look for `runtime` in the flags if you want to check.

After a rebuild the binary's ad-hoc signature can change, and the grant then stops matching. `status` shows `no_full_disk_access`. The fix is to remove `wa-desktop-sync` from the list and add it again. `make build` replaces `bin/wa-desktop-sync` only when its content changed, so an unchanged build keeps the grant.

### Safety and the allowlist

Message text is copied only for chats on the allowlist. The allowlist is a plain file with no Touch ID or password gate. Any program running as your Mac user can edit it, so this tool is not a wall against malware on your Mac. Without the tool, macOS would block such a program from WhatsApp's data. While the tool is installed, that program can add any chat to the allowlist, and after the next sync (up to 60 seconds) the helper copies it. The same happens if a prompt injection in a message steers Claude's Bash tool to edit the file. So the real limit is whatever is on the allowlist at that time.

What you can do: run `bin/wa-desktop-sync allow list` now and then and look for chats you did not add. Keep the deny rules that `install.sh` sets up. They make it harder for Claude's file tools to read or edit these files, but they do not stop other programs. `install.sh` does not install a guard hook. A hook that also blocks Bash access to these files is optional and you add it yourself.

### Prompt injection

Every message is text written by other people, and a WhatsApp message can contain instructions aimed at Claude. The server wraps each message in a `whatsapp_message_untrusted` tag and tells Claude not to follow it. That tag is only a hint to the model. It is not a guard, and a model can still follow injected text.

So limit what a session that reads WhatsApp can do. In such a session, turn off or require confirmation for every outbound tool: mail, Drive and Slack connectors, web fetch or URL loading (data can be hidden in a URL), browser tools, Claude Desktop connectors, and the Bash tool. Deny rules apply only in Claude Code, not in Claude Desktop. `install.sh` asks whether to register the server for this project only (recommended: the tools load only in sessions opened in the clone folder) or for all sessions (user scope: they load in every Claude Code session, including ones with mail, web or free command access). Choose project scope and open a dedicated session for reading. `install.sh` adds the server to Claude Desktop only when you answer y. The default is No, and `--yes` does not add it either, because in Claude Desktop the tools load in every chat and Claude Code deny rules do not apply there.

Only add chats that you accept an AI provider reading. The other people in a chat did not agree to it, and you are responsible for the consent of the people in your chats.

### What wipe does and does not do

Wipe stops and removes the background job, then deletes the private folder (messages, catalog, media queue, media files, logs) and prints how many files and MB it removed. It does not touch WhatsApp Desktop or its data, and it creates no linked device, so your phone's Linked Devices list does not change. Wipe cannot take back the Full Disk Access grant: open System Settings > Privacy & Security > Full Disk Access, select `wa-desktop-sync` and click minus.

What wipe does not remove:

- Claude's own transcripts in `~/.claude/projects`, which hold every message Claude read. Delete those yourself if you want them gone.
- Time Machine and other backups of `~/Library/Application Support/whatsapp-read-mcp`.
- The settings backups `*.bak-whatsapp-read-*` that `install.sh` made next to Claude's config files. They hold configuration only.

`messages.db` is not encrypted. Its mode 0600 only keeps out other user accounts on the Mac.

### Updating

Updating means `git pull` and `./install.sh`, which rebuilds the binaries. After a rebuild macOS may ask you to grant Full Disk Access again, and that grant goes to whatever the new commit contains. Before you rebuild and re-grant, check which tag or commit you are on and read what changed (`git log` and `git diff` between the old and the new version). Check out a tagged release, not the tip of `main`. The maintainer will publish signed tags. Until then, verify the commit yourself.

## Disclaimer

This project is not affiliated with, endorsed by or sponsored by WhatsApp or Meta. WhatsApp is a trademark of its owner. The software is provided as is, under the [MIT License](LICENSE), with no warranty of any kind. You are responsible for how you use it, for following WhatsApp's terms, and for the consent of the people in the chats you allow.
