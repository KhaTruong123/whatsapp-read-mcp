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
		echo "Cách dùng: ./install.sh [--yes]"
		exit 0
		;;
	*)
		echo "Không hiểu tùy chọn: $arg" >&2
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
	echo "Dừng: $*" >&2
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
		echo "(không có câu trả lời, bỏ qua)"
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
		echo "$1 [y/N] -> N (--yes không tự thêm mục này)"
		return 1
	fi
	printf '%s [y/N] ' "$1"
	local answer
	if ! IFS= read -r answer; then
		echo
		echo "(không có câu trả lời, bỏ qua)"
		return 1
	fi
	case "$answer" in
	y | Y | yes | YES) return 0 ;;
	*) return 1 ;;
	esac
}

echo "== 1. Kiểm tra máy"
[ "$(uname -s)" = Darwin ] || die "tool này chỉ chạy trên macOS."
macos_major=$(sw_vers -productVersion | cut -d. -f1)
[ "$macos_major" -ge 14 ] 2>/dev/null || die "cần macOS 14 trở lên (máy này: $(sw_vers -productVersion))."
if [ ! -d "$APP_PATH" ]; then
	echo "Không thấy app WhatsApp Desktop ($APP_PATH)."
	echo "Cài app từ App Store: https://apps.apple.com/app/whatsapp-messenger/id310633997 rồi đăng nhập, sau đó chạy lại ./install.sh"
	exit 1
fi
account_home=$(dscl . -read "/Users/$(id -un)" NFSHomeDirectory 2>/dev/null | sed 's/^NFSHomeDirectory: //') || account_home=""
if [ -n "$account_home" ] && [ "$account_home" != "$HOME" ]; then
	die "biến HOME ($HOME) khác thư mục home của tài khoản ($account_home). Mở Terminal mới, đăng nhập đúng tài khoản rồi chạy lại."
fi
xcode-select -p >/dev/null 2>&1 || die "máy chưa có Command Line Tools (cần cho lệnh make). Chạy: xcode-select --install, đợi cài xong, rồi chạy lại ./install.sh"

echo "== 2. Kiểm tra Go"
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
	echo "Cần Go ${need_major}.${need_minor} trở lên."
	if command -v brew >/dev/null 2>&1; then
		ask "Cài hoặc nâng Go bằng Homebrew?" || die "không có Go phù hợp."
		brew install go || brew upgrade go
		go_ok || die "cài Go xong nhưng vẫn không đủ phiên bản. Mở Terminal mới rồi chạy lại."
	else
		echo "Không thấy Homebrew. Tải Go ở https://go.dev/dl/ rồi chạy lại ./install.sh"
		exit 1
	fi
fi
echo "Go: $(go version)"

echo "== 3. Build"
(cd "$CLONE" && CGO_ENABLED=0 make build)
[ -x "$HELPER" ] && [ -x "$MCP_BIN" ] || die "build xong nhưng không thấy bin/wa-desktop-sync hoặc bin/wa-mcp."

CONFIG_TOOL=$(mktemp -d)/claude-config
trap 'rm -rf "$(dirname "$CONFIG_TOOL")"' EXIT
(cd "$CLONE" && go build -o "$CONFIG_TOOL" scripts/claude-config.go)

echo "== 4. Công việc chạy nền"
"$HELPER" install

echo "== 5. Đăng ký với Claude"
registered=0
if command -v claude >/dev/null 2>&1; then
	if ask "Đăng ký với Claude Code (claude mcp add)?"; then
		# The recommended scope loads the tools only in sessions opened in this
		# folder. User scope loads them in every Claude Code session.
		scope=local
		if [ "$YES" = 0 ]; then
			echo "Đăng ký cho phạm vi nào?"
			echo "  1) Chỉ dự án này (khuyên dùng): công cụ WhatsApp chỉ có trong phiên Claude Code mở ở thư mục $CLONE"
			echo "  2) Mọi phiên (user scope): công cụ WhatsApp có trong MỌI phiên Claude Code, kể cả phiên có quyền gửi mail hoặc chạy lệnh tự do"
			printf 'Chọn 1 hoặc 2 [1]: '
			IFS= read -r scope_answer || scope_answer=""
			echo
			[ "$scope_answer" = 2 ] && scope=user
		fi
		(cd "$CLONE" && claude mcp remove "$SERVER_NAME" -s "$scope" >/dev/null 2>&1 || true)
		(cd "$CLONE" && claude mcp add --scope "$scope" "$SERVER_NAME" -- "$MCP_BIN")
		if [ "$scope" = local ]; then
			echo "Đã đăng ký cho dự án này. Để đọc WhatsApp, mở Claude Code trong thư mục: $CLONE"
		else
			echo "Đã đăng ký cho mọi phiên Claude Code (user scope)."
		fi
		registered=1
	fi
fi
if [ -f "$DESKTOP_CONFIG" ]; then
	echo "Lưu ý: trong Claude Desktop, công cụ WhatsApp có trong MỌI cuộc trò chuyện, và quy tắc chặn (deny rules) của Claude Code không áp dụng ở đó."
	if ask_default_no "Thêm vào Claude Desktop ($DESKTOP_CONFIG, có bản sao lưu trước)?"; then
		result=$("$CONFIG_TOOL" server-add "$DESKTOP_CONFIG" "$SERVER_NAME" "$MCP_BIN")
		echo "Claude Desktop: $result"
		registered=1
	fi
fi
if [ "$registered" = 0 ]; then
	echo "Chưa đăng ký với Claude nào. Nếu cần, thêm đoạn này vào file cấu hình MCP của Claude:"
	printf '{ "mcpServers": { "%s": { "command": "%s" } } }\n' "$SERVER_NAME" "$MCP_BIN"
fi

echo "== 6. Quy tắc chặn Claude đọc thẳng file dữ liệu (khuyên bật)"
if [ -d "$HOME/.claude" ] || command -v claude >/dev/null 2>&1; then
	if ask "Thêm quy tắc chặn vào $SETTINGS (có bản sao lưu trước)?"; then
		result=$("$CONFIG_TOOL" deny-add "$SETTINGS" \
			"Read(/$DATA_DIR/*.db*)" \
			"Read(/$DATA_DIR/allowlist.json)" \
			"Read(/$DATA_DIR/logs/**)" \
			"Edit(/$DATA_DIR/**)" \
			"Read(/$CONTAINER/**)")
		echo "Quy tắc chặn: $result"
	fi
else
	echo "Không thấy Claude Code, bỏ qua."
fi

echo "== 7. Quyền Full Disk Access"
echo "macOS bảo vệ dữ liệu của WhatsApp. Chỉ cấp quyền này cho đúng một chương trình:"
echo
echo "    $HELPER"
echo
echo "Trong cửa sổ sắp mở: bấm +, nhấn Cmd-Shift-G, dán đường dẫn trên, bấm Open, rồi bật công tắc."
echo "Không thêm Terminal hay chương trình nào khác. Nếu sau này bạn build lại, cấp lại quyền."
open "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles" || true
if [ "$YES" = 0 ]; then
	printf 'Cấp xong thì nhấn Enter để kiểm tra... '
	IFS= read -r _ || true
	echo
fi
"$HELPER" status || true
echo "(Việc đọc dữ liệu chạy nền mỗi 60 giây. Nếu trạng thái chưa đổi, đợi 1 đến 2 phút rồi chạy: $HELPER status)"

echo "== 8. Bước tiếp theo"
echo "Chưa có nhóm nào được phép đọc. Thêm một nhóm bằng lệnh sau trong Terminal:"
echo "    \"$HELPER\" allow add \"<tên nhóm>\""
