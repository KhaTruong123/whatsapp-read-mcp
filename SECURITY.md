# Security

## Reporting a problem

Use GitHub's private vulnerability reporting: open the Security tab of this repository and choose "Report a vulnerability". Please do not post details in a public issue before the maintainer has had a chance to answer. Do not attach real chat names, phone numbers or message text to a report. Describe the problem with made-up data.

If the Security tab offers no private reporting, open a public issue that says only that you have a security report and ask for a private channel. Put no details in it.

## What the tool is built to do

- It reads WhatsApp Desktop's local database in place, read-only, and writes no copy of it.
- It stores messages only for chats on the allowlist, in `~/Library/Application Support/whatsapp-read-mcp` (folder mode 0700, files 0600). Names and chat IDs of chats that are not allowed are not stored. `allow add` searches chat names in the Desktop database at the moment you ask and saves only the chat you pick.
- Only `wa-desktop-sync` needs Full Disk Access. The MCP server `wa-mcp` never opens WhatsApp's data.
- The MCP server has no tool that sends, edits, deletes or changes the allowlist. It uses stdio only, with no network listener.
- Message text is returned to Claude inside `whatsapp_message_untrusted` tags with control characters made visible.

## Threat model

In scope: a malicious message in an allowed chat that tries to steer Claude into leaking or reading more, a file or link swapped inside the data folder, and a WhatsApp Desktop update that changes the database layout (the sync stops with `schema_changed`).

Out of scope: malware that already runs as your Mac user (see the first limit below), someone with physical access to an unlocked Mac, and server-side behavior of WhatsApp or Anthropic.

## Known limits

- The allowlist is a plain file with no Touch ID or password gate. Any program running as your user can edit it, so this tool is not a wall against malware on your Mac. After the next sync (up to 60 seconds) the chats on the list are copied.
- Full Disk Access opens all protected data on the Mac (Mail, Messages, Safari and other apps' folders), not only WhatsApp. The code reads only WhatsApp's database, but a bad build of `wa-desktop-sync` would have the same reach. Check what you build before you grant it.
- The `whatsapp_message_untrusted` tag is a hint to Claude, not a guard. A WhatsApp message can contain instructions, and a model can still follow them. Turn off or require confirmation for mail, Drive, browser, web fetch and other outbound tools in any session that reads WhatsApp.
- `messages.db` is not encrypted. Mode 0600 only keeps out other user accounts. FileVault is your protection at rest.
- Whatever Claude reads is sent to Anthropic and stays in Claude's local transcripts under `~/.claude/projects`.
- The update path is `git pull` and a rebuild. A build that asks for Full Disk Access again gives the new code that access, so read what changed first.

## Tested on

macOS 14 and later, with WhatsApp Desktop for Mac and the database layout that the sync checks for at every run. If WhatsApp changes the layout, `status` shows `schema_changed` and nothing is read.
