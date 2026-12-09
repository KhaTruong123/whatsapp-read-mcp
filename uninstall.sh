#!/bin/bash
# Removes what install.sh set up. Usage: ./uninstall.sh [--yes]
# --yes accepts the Claude config changes. Deleting the data always asks you to
# type WIPE yourself, so --yes never skips that.
set -euo pipefail

YES=0
for arg in "$@"; do
	case "$arg" in
	--yes | -y) YES=1 ;;
	-h | --help)
		echo "Usage: ./uninstall.sh [--yes]"
		exit 0
		;;
	*)
		echo "Unknown option: $arg" >&2
		exit 2
		;;
	esac
done

CLONE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
SERVER_NAME=whatsapp-read
HELPER="$CLONE/bin/wa-desktop-sync"
DESKTOP_CONFIG="$HOME/Library/Application Support/Claude/claude_desktop_config.json"
SETTINGS="$HOME/.claude/settings.json"
DATA_DIR="$HOME/Library/Application Support/whatsapp-read-mcp"
CONTAINER="$HOME/Library/Group Containers/group.net.whatsapp.WhatsApp.shared"

ask() {
	if [ "$YES" = 1 ]; then
		echo "$1 [Y/n] -> Y (--yes)"
		return 0
	fi
	printf '%s [Y/n] ' "$1"
	local answer
	if ! IFS= read -r answer; then
		echo
		return 1
	fi
	case "$answer" in
	"" | y | Y | yes | YES) return 0 ;;
	*) return 1 ;;
	esac
}

echo "== 1. Deleting the data and the background job"
if [ -x "$HELPER" ]; then
	"$HELPER" wipe || { echo "Stopped: the data was not deleted (wipe did not finish). Run ./uninstall.sh again when you are ready." >&2; exit 1; }
else
	echo "$HELPER not found. Skipping the data deletion. If it was installed, rebuild (make build) and run ./uninstall.sh again."
fi

echo "== 2. Removing the registration from Claude"
if command -v claude >/dev/null 2>&1; then
	if ask "Remove from Claude Code?"; then
		claude mcp remove "$SERVER_NAME" -s user >/dev/null 2>&1 || true
		(cd "$CLONE" && claude mcp remove "$SERVER_NAME" -s local >/dev/null 2>&1 || true)
	fi
fi

config_tool_ready=0
if command -v go >/dev/null 2>&1; then
	CONFIG_TOOL=$(mktemp -d)/claude-config
	trap 'rm -rf "$(dirname "$CONFIG_TOOL")"' EXIT
	if (cd "$CLONE" && go build -o "$CONFIG_TOOL" scripts/claude-config.go); then
		config_tool_ready=1
	fi
fi
if [ "$config_tool_ready" = 1 ]; then
	if [ -f "$DESKTOP_CONFIG" ] && ask "Remove from Claude Desktop (backed up first)?"; then
		echo "Claude Desktop: $("$CONFIG_TOOL" server-remove "$DESKTOP_CONFIG" "$SERVER_NAME")"
	fi
	if [ -f "$SETTINGS" ] && ask "Remove the deny rules from $SETTINGS (backed up first)?"; then
		echo "Deny rules: $("$CONFIG_TOOL" deny-remove "$SETTINGS" \
			"Read(/$DATA_DIR/*.db*)" \
			"Read(/$DATA_DIR/allowlist.json)" \
			"Read(/$DATA_DIR/logs/**)" \
			"Edit(/$DATA_DIR/**)" \
			"Write(/$DATA_DIR/**)" \
			"Read(/$CONTAINER/**)")"
	fi
else
	echo "Go is not available to edit the config files. Remove the $SERVER_NAME entry in $DESKTOP_CONFIG and the deny rules in $SETTINGS yourself, if present."
fi

echo "== 3. The last step is yours"
echo "Open System Settings > Privacy & Security > Full Disk Access, select wa-desktop-sync and click the minus button."
echo "This folder ($CLONE) is not deleted. To remove it completely, drag it to the Trash."
