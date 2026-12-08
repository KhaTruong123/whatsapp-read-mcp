# whatsapp-read-mcp

A read-only MCP server that lets Claude Code read WhatsApp chats you put on an allowlist. It has no way to send, react, mark as read or change anything on WhatsApp.

Technical reference in English. The main README is in Vietnamese: `README.md`. Install with `./install.sh`; remove with `./uninstall.sh`. `make check` runs the tests, the linter, the secret and personal-data scans, and the install test in a throwaway home folder.

## Route B: the background helper (wa-desktop-sync)

Claude never opens WhatsApp Desktop's database. One small program, `wa-desktop-sync`, does that every 60 seconds (and again within seconds when you change the allowlist or ask for a media file). It copies only the chats on your allowlist into a private folder, `~/Library/Application Support/whatsapp-read-mcp`. The MCP server reads only that folder.

### Commands

| Command | Does |
|---|---|
| `bin/wa-desktop-sync install` | Creates the private folder and loads the background job `local.whatsapp-read-mcp.desktop-sync`. |
| `bin/wa-desktop-sync install --print-plist` | Prints the job file without writing or loading anything. |
| `bin/wa-desktop-sync uninstall` | Stops the job and deletes its plist. Your data stays. |
| `bin/wa-desktop-sync allow add <words>` | Finds a chat by name in the catalog from the last sync, then asks you to type `ALLOW`. Terminal only, no Touch ID or password. |
| `bin/wa-desktop-sync allow remove <words>` / `allow list` | Stops allowing a chat / shows the allowed chats. |
| `bin/wa-desktop-sync status` | Shows counts, the state of the last sync (`ok`, `no_full_disk_access`, `source_not_found`, `source_busy`, `schema_changed`), degraded features and the last run time. |
| `bin/wa-desktop-sync status --schema` | Prints the table and column names found in the Desktop database. Names only. |
| `bin/wa-desktop-sync wipe` | Deletes the private folder and the background job after you type `WIPE`. Terminal only. |

Only the background job opens the Desktop database. Terminal has no Full Disk Access, so every command you type works from the private folder alone. That is why `allow add` can only find chats the background job has already seen, and why `status` shows what the last background run found.

The helper refuses to run if the private folder is a symbolic link.

### Full Disk Access

macOS protects WhatsApp's data. Grant access to this one binary only:

1. Run `make build`.
2. Open System Settings > Privacy & Security > Full Disk Access and click "+".
3. Press Cmd-Shift-G, paste the full path of `bin/wa-desktop-sync` in your clone of this repo, click Open, and switch it on.
4. Run `bin/wa-desktop-sync install`.

Do not add Terminal or any other program.

`make build` signs both binaries ad hoc with the hardened runtime (`codesign -s - -o runtime`). The hardened runtime stops another program from injecting code into the helper through `DYLD_INSERT_LIBRARIES`, and the helper holds Full Disk Access. Signing changes the binary's code identity, so grant Full Disk Access after the final build, not before. Run `codesign -dv bin/wa-desktop-sync` and look for `runtime` in the flags if you want to check.

After a rebuild the binary's ad-hoc signature can change, and the grant then stops matching. `status` shows `no_full_disk_access`. The fix is to remove `wa-desktop-sync` from the list and add it again. `make build` replaces `bin/wa-desktop-sync` only when its content changed, so an unchanged build keeps the grant.

### Safety and the allowlist

The private folder holds only chats that are on the allowlist. The allowlist itself is a plain file with no Touch ID or password gate. Any program running as your Mac user can edit it directly, including Claude's Bash tool if a prompt injection in a message steers it. After the next sync the helper copies that chat. So the real limit is "whatever is on the allowlist at the time". The project owner accepted this residual risk on 08/12.

What you can do: run `bin/wa-desktop-sync allow list` now and then and look for chats you did not add. Keep the deny rules that `install.sh` sets up. They make it harder for Claude's file tools to read or edit these files, but they do not stop other programs. `install.sh` does not install a guard hook. A hook that also blocks Bash access to these files is optional and you add it yourself. Do not read WhatsApp in a Claude session that can run commands freely.

### What wipe does and does not do

Wipe stops and removes the background job, then deletes the private folder (messages, catalog, media queue, media files, logs) and prints how many files and MB it removed. It does not touch WhatsApp Desktop or its data, and no linked device exists in this route, so your phone's Linked Devices list does not change. Wipe cannot take back the Full Disk Access grant: open System Settings > Privacy & Security > Full Disk Access, select `wa-desktop-sync` and click minus.
