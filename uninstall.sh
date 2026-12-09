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
		echo "Cách dùng: ./uninstall.sh [--yes]"
		exit 0
		;;
	*)
		echo "Không hiểu tùy chọn: $arg" >&2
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

echo "== 1. Xóa dữ liệu và công việc chạy nền"
if [ -x "$HELPER" ]; then
	"$HELPER" wipe || { echo "Dừng: chưa xóa dữ liệu (wipe không hoàn tất). Chạy lại ./uninstall.sh khi sẵn sàng." >&2; exit 1; }
else
	echo "Không thấy $HELPER. Bỏ qua bước xóa dữ liệu. Nếu đã cài, build lại (make build) rồi chạy lại ./uninstall.sh"
fi

echo "== 2. Gỡ đăng ký với Claude"
if command -v claude >/dev/null 2>&1; then
	if ask "Gỡ khỏi Claude Code?"; then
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
	if [ -f "$DESKTOP_CONFIG" ] && ask "Gỡ khỏi Claude Desktop (có bản sao lưu trước)?"; then
		echo "Claude Desktop: $("$CONFIG_TOOL" server-remove "$DESKTOP_CONFIG" "$SERVER_NAME")"
	fi
	if [ -f "$SETTINGS" ] && ask "Gỡ các quy tắc chặn khỏi $SETTINGS (có bản sao lưu trước)?"; then
		echo "Quy tắc chặn: $("$CONFIG_TOOL" deny-remove "$SETTINGS" \
			"Read(/$DATA_DIR/*.db*)" \
			"Read(/$DATA_DIR/allowlist.json)" \
			"Read(/$DATA_DIR/logs/**)" \
			"Edit(/$DATA_DIR/**)" \
			"Write(/$DATA_DIR/**)" \
			"Read(/$CONTAINER/**)")"
	fi
else
	echo "Không có Go để sửa file cấu hình. Tự gỡ mục $SERVER_NAME trong $DESKTOP_CONFIG và các quy tắc chặn trong $SETTINGS nếu có."
fi

echo "== 3. Việc cuối bạn tự làm"
echo "Mở System Settings > Privacy & Security > Full Disk Access, chọn wa-desktop-sync, bấm dấu trừ."
echo "Thư mục này ($CLONE) không bị xóa. Muốn xóa hẳn thì kéo vào thùng rác."
