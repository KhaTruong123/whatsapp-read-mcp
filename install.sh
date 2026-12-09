#!/bin/bash
# One-command install for one Mac and one user. Usage: ./install.sh [--yes]
#
# It builds the two programs, sets up the background job, and (after asking)
# registers the MCP server with Claude Code and adds deny rules for the data
# files. Claude Desktop is added only on an explicit y, never by --yes.
# It never uses sudo, never turns off a macOS protection, and never grants Full
# Disk Access itself. --yes answers every question with the recommended answer (No for Claude Desktop).
# WA_INSTALL_APP_PATH changes where the WhatsApp app is looked for; tests use it.
set -euo pipefail

YES=0
for arg in "$@"; do
	case "$arg" in
	--yes | -y) YES=1 ;;
	-h | --help)
		echo "Usage: ./install.sh [--yes]"
		exit 0
		;;
	*)
		echo "Unknown option: $arg" >&2
		exit 2
		;;
	esac
done

CLONE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
APP_PATH=${WA_INSTALL_APP_PATH:-/Applications/WhatsApp.app}
SERVER_NAME=whatsapp-read
HELPER="$CLONE/bin/wa-desktop-sync"
MCP_BIN="$CLONE/bin/wa-mcp"
DESKTOP_CONFIG="$HOME/Library/Application Support/Claude/claude_desktop_config.json"
SETTINGS="$HOME/.claude/settings.json"
DATA_DIR="$HOME/Library/Application Support/whatsapp-read-mcp"
CONTAINER="$HOME/Library/Group Containers/group.net.whatsapp.WhatsApp.shared"

die() {
	echo "Stopped: $*" >&2
	exit 1
}

# ask QUESTION: the recommended answer is Y. With no answer at all (input
# closed), the answer is no, so an unattended run changes nothing.
ask() {
	if [ "$YES" = 1 ]; then
		echo "$1 [Y/n] -> Y (--yes)"
		return 0
	fi
	printf '%s [Y/n] ' "$1"
	local answer
	if ! IFS= read -r answer; then
		echo
		echo "(no answer, skipping)"
		return 1
	fi
	case "$answer" in
	"" | y | Y | yes | YES) return 0 ;;
	*) return 1 ;;
	esac
}

# ask_default_no QUESTION: the recommended answer is N. --yes and an empty
# answer both mean no, so only an explicit y or yes changes anything.
ask_default_no() {
	if [ "$YES" = 1 ]; then
		echo "$1 [y/N] -> N (--yes never adds this)"
		return 1
	fi
	printf '%s [y/N] ' "$1"
	local answer
	if ! IFS= read -r answer; then
		echo
		echo "(no answer, skipping)"
		return 1
	fi
	case "$answer" in
	y | Y | yes | YES) return 0 ;;
	*) return 1 ;;
	esac
}

echo "== 1. Checking this Mac"
[ "$(uname -s)" = Darwin ] || die "this tool runs only on macOS."
macos_major=$(sw_vers -productVersion | cut -d. -f1)
[ "$macos_major" -ge 14 ] 2>/dev/null || die "macOS 14 or later is required (this Mac: $(sw_vers -productVersion))."
if [ ! -d "$APP_PATH" ]; then
	echo "WhatsApp Desktop not found ($APP_PATH)."
	echo "Install the app from the App Store: https://apps.apple.com/app/whatsapp-messenger/id310633997, sign in, then run ./install.sh again."
	exit 1
fi
account_home=$(dscl . -read "/Users/$(id -un)" NFSHomeDirectory 2>/dev/null | sed 's/^NFSHomeDirectory: //') || account_home=""
if [ -n "$account_home" ] && [ "$account_home" != "$HOME" ]; then
	die "the HOME variable ($HOME) differs from the account home folder ($account_home). Open a new Terminal, sign in to the right account and run this again."
fi
xcode-select -p >/dev/null 2>&1 || die "Command Line Tools are missing (make needs them). Run: xcode-select --install, wait for it to finish, then run ./install.sh again."

echo "== 2. Checking Go"
need=$(awk '/^go /{print $2; exit}' "$CLONE/go.mod")
need_major=${need%%.*}
need_minor=${need#*.}
need_minor=${need_minor%%.*}
go_ok() {
	command -v go >/dev/null 2>&1 || return 1
	local have major minor
	have=$(go version | sed -n 's/.*go\([0-9][0-9]*\.[0-9][0-9]*\).*/\1/p')
	[ -n "$have" ] || return 1
	major=${have%%.*}
	minor=${have#*.}
	[ "$major" -gt "$need_major" ] || { [ "$major" -eq "$need_major" ] && [ "$minor" -ge "$need_minor" ]; }
}
if ! go_ok; then
	echo "Go ${need_major}.${need_minor} or later is required."
	if command -v brew >/dev/null 2>&1; then
		ask "Install or upgrade Go with Homebrew?" || die "no suitable Go."
		brew install go || brew upgrade go
		go_ok || die "Go was installed but the version is still too old. Open a new Terminal and run this again."
	else
		echo "Homebrew not found. Download Go from https://go.dev/dl/ and run ./install.sh again."
		exit 1
	fi
fi
echo "Go: $(go version)"

echo "== 3. Build"
(cd "$CLONE" && CGO_ENABLED=0 make build)
[ -x "$HELPER" ] && [ -x "$MCP_BIN" ] || die "the build finished but bin/wa-desktop-sync or bin/wa-mcp is missing."

CONFIG_TOOL=$(mktemp -d)/claude-config
trap 'rm -rf "$(dirname "$CONFIG_TOOL")"' EXIT
(cd "$CLONE" && go build -o "$CONFIG_TOOL" scripts/claude-config.go)

echo "== 4. Background job"
"$HELPER" install

echo "== 5. Registering with Claude"
registered=0
if command -v claude >/dev/null 2>&1; then
	if ask "Register with Claude Code (claude mcp add)?"; then
		# The recommended scope loads the tools only in sessions opened in this
		# folder. User scope loads them in every Claude Code session.
		scope=local
		if [ "$YES" = 0 ]; then
			echo "Which scope should it be registered for?"
			echo "  1) This project only (recommended): the WhatsApp tools load only in Claude Code sessions opened in the folder $CLONE"
			echo "  2) All sessions (user scope): the WhatsApp tools load in EVERY Claude Code session, including sessions that can send mail, browse the web or run commands freely"
			printf 'Choose 1 or 2 [1]: '
			IFS= read -r scope_answer || scope_answer=""
			echo
			[ "$scope_answer" = 2 ] && scope=user
		fi
		(cd "$CLONE" && claude mcp remove "$SERVER_NAME" -s "$scope" >/dev/null 2>&1 || true)
		(cd "$CLONE" && claude mcp add --scope "$scope" "$SERVER_NAME" -- "$MCP_BIN")
		if [ "$scope" = local ]; then
			echo "Registered for this project. To read WhatsApp, open Claude Code in this folder: $CLONE"
		else
			echo "Registered for all Claude Code sessions (user scope)."
		fi
		registered=1
	fi
fi
if [ -f "$DESKTOP_CONFIG" ]; then
	echo "Note: in Claude Desktop, the WhatsApp tools load in EVERY conversation, and the Claude Code deny rules do not apply there."
	if ask_default_no "Add to Claude Desktop ($DESKTOP_CONFIG, backed up first)?"; then
		result=$("$CONFIG_TOOL" server-add "$DESKTOP_CONFIG" "$SERVER_NAME" "$MCP_BIN")
		echo "Claude Desktop: $result"
		registered=1
	fi
fi
if [ "$registered" = 0 ]; then
	echo "Not registered with any Claude app. If you need it, add this to the MCP config file of your Claude app:"
	printf '{ "mcpServers": { "%s": { "command": "%s" } } }\n' "$SERVER_NAME" "$MCP_BIN"
fi

echo "== 6. Deny rules that stop Claude from reading the data files directly (recommended)"
if [ -d "$HOME/.claude" ] || command -v claude >/dev/null 2>&1; then
	if ask "Add the deny rules to $SETTINGS (backed up first)?"; then
		result=$("$CONFIG_TOOL" deny-add "$SETTINGS" \
			"Read(/$DATA_DIR/*.db*)" \
			"Read(/$DATA_DIR/allowlist.json)" \
			"Read(/$DATA_DIR/logs/**)" \
			"Edit(/$DATA_DIR/**)" \
			"Read(/$CONTAINER/**)")
		echo "Deny rules: $result"
	fi
else
	echo "Claude Code not found, skipping."
fi

echo "== 7. Full Disk Access"
echo "macOS protects the WhatsApp data. Grant this permission to exactly one program:"
echo
echo "    $HELPER"
echo
echo "In the window that opens next: click +, press Cmd-Shift-G, paste the path above, click Open, then switch it on."
echo "Do not add Terminal or any other program. If you rebuild later, grant the permission again."
open "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles" || true
if [ "$YES" = 0 ]; then
	printf 'Press Enter to check once you have granted it... '
	IFS= read -r _ || true
	echo
fi
"$HELPER" status || true
echo "(The background job reads the data every 60 seconds. If the status has not changed, wait 1 to 2 minutes and run: $HELPER status)"

echo "== 8. Next step"
echo "No chat is allowed yet. Add one with this command in Terminal:"
echo "    \"$HELPER\" allow add \"<chat name>\""
