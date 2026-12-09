#!/bin/bash
# Runs install.sh and uninstall.sh against a throwaway home folder with stub
# claude, make, open, dscl and brew programs. Nothing here loads a launchd job,
# asks for Full Disk Access or touches the real WhatsApp container: the helper
# is a stub script that only records its arguments and makes the files the real
# one would make. The real helper is covered by the Go tests.
set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
REAL_GO=$(command -v go)
GOROOT_REAL=$("$REAL_GO" env GOROOT)
export GOCACHE GOMODCACHE GOPATH
GOCACHE=$("$REAL_GO" env GOCACHE)
GOMODCACHE=$("$REAL_GO" env GOMODCACHE)
GOPATH=$("$REAL_GO" env GOPATH)
export GOROOT="$GOROOT_REAL"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

fail() { echo "FAIL: $*"; failures=$((failures + 1)); }
ok() { echo "ok: $*"; }
check() { # description, command...
	local d=$1
	shift
	if "$@" >/dev/null 2>&1; then ok "$d"; else fail "$d"; fi
}

# A clone with spaces in its path and a home folder with a made-up name.
clone="$work/my clone"
mkdir -p "$clone"
(cd "$ROOT" && git ls-files --cached --others --exclude-standard) | while IFS= read -r f; do
	[ -f "$ROOT/$f" ] || continue
	mkdir -p "$clone/$(dirname "$f")"
	cp "$ROOT/$f" "$clone/$f"
done
mkdir -p "$work/gobin"
ln -s "$REAL_GO" "$work/gobin/go"

stubs="$work/stubs"
mkdir -p "$stubs"
export WA_TEST_LOG="$work/calls.log"
: >"$WA_TEST_LOG"

cat >"$stubs/claude" <<'STUB'
#!/bin/sh
echo "claude $*" >>"$WA_TEST_LOG"
state="$HOME/.claude-stub-servers"
case "$1 $2" in
"mcp add") shift 2; name=; while [ "$#" -gt 0 ]; do case "$1" in --scope) shift 2; continue;; --) shift; break;; *) [ -z "$name" ] && name=$1;; esac; shift; done
	echo "$name $*" >>"$state" ;;
"mcp remove") [ -f "$state" ] && grep -v "^$3 " "$state" >"$state.new"; [ -f "$state.new" ] && mv "$state.new" "$state"; exit 0 ;;
"mcp get") [ -f "$state" ] && grep -q "^$3 " "$state" ;;
esac
STUB
cat >"$stubs/open" <<'STUB'
#!/bin/sh
echo "open $*" >>"$WA_TEST_LOG"
STUB
cat >"$stubs/dscl" <<'STUB'
#!/bin/sh
echo "NFSHomeDirectory: ${WA_TEST_ACCOUNT_HOME:-$HOME}"
STUB
cat >"$stubs/make" <<'STUB'
#!/bin/sh
echo "make $* CGO_ENABLED=${CGO_ENABLED:-}" >>"$WA_TEST_LOG"
mkdir -p bin
printf '#!/bin/sh\nexit 0\n' >bin/wa-mcp
cat >bin/wa-desktop-sync <<'HELPER'
#!/bin/sh
echo "helper $*" >>"$WA_TEST_LOG"
data="$HOME/Library/Application Support/whatsapp-read-mcp"
plist="$HOME/Library/LaunchAgents/local.whatsapp-read-mcp.desktop-sync.plist"
case "$1" in
install) mkdir -p "$HOME/Library/LaunchAgents"; mkdir -m 700 -p "$data"; echo "<plist/>" >"$plist" ;;
wipe) rm -rf "$data" "$plist" ;;
status) echo "state: no_full_disk_access" ;;
esac
HELPER
chmod +x bin/wa-mcp bin/wa-desktop-sync
STUB
chmod +x "$stubs"/*

base_path="$stubs:$work/gobin:/usr/bin:/bin:/usr/sbin:/sbin"

new_home() { # name -> prints path
	local h="$work/homes/$1"
	mkdir -p "$h"
	echo "$h"
}
run_install() { # home, stdin file, args...
	local h=$1 in=$2
	shift 2
	(cd "$work" && HOME="$h" PATH="$base_path" WA_INSTALL_APP_PATH="$work/WhatsApp.app" "$clone/install.sh" "$@" <"$in")
}
run_uninstall() {
	local h=$1 in=$2
	shift 2
	(cd "$work" && HOME="$h" PATH="$base_path" "$clone/uninstall.sh" "$@" <"$in")
}
mkdir -p "$work/WhatsApp.app"
: >"$work/empty"
printf 'n\nn\nn\nn\nn\nn\n' >"$work/no-answers"

real_bin_mtime=$(stat -f %m "$ROOT/bin" 2>/dev/null || echo none)

# 1. install --yes twice, then uninstall --yes.
h=$(new_home zed.example)
mkdir -p "$h/Library/Application Support/Claude" "$h/.claude"
echo '{"mcpServers":{"other":{"command":"/bin/other"}},"keep":1}' >"$h/Library/Application Support/Claude/claude_desktop_config.json"
echo '{"theme":"dark","permissions":{"deny":["Read(//x)"]}}' >"$h/.claude/settings.json"
cp "$h/Library/Application Support/Claude/claude_desktop_config.json" "$work/desktop.orig"
cp "$h/.claude/settings.json" "$work/settings.orig"

if run_install "$h" "$work/empty" --yes >"$work/install1.log" 2>&1; then ok "first install --yes exits 0"; else fail "first install --yes"; cat "$work/install1.log"; fi
if run_install "$h" "$work/empty" --yes >"$work/install2.log" 2>&1; then ok "second install --yes exits 0"; else fail "second install --yes"; cat "$work/install2.log"; fi

check "--yes did not touch the Claude Desktop config" cmp -s "$work/desktop.orig" "$h/Library/Application Support/Claude/claude_desktop_config.json"
check "--yes made no Claude Desktop backup" sh -c "[ -z \"\$(find '$h/Library/Application Support/Claude' -name '*bak-whatsapp-read*')\" ]"
# Only an explicit y adds the server to Claude Desktop.
printf 'y\n1\ny\ny\n\n' >"$work/desktop-yes"
if run_install "$h" "$work/desktop-yes" >"$work/install3.log" 2>&1; then ok "install answering y for Claude Desktop exits 0"; else fail "install answering y for Claude Desktop"; cat "$work/install3.log"; fi
check "the Desktop question explains the risk" grep -q "MỌI cuộc trò chuyện" "$work/install3.log"

data="$h/Library/Application Support/whatsapp-read-mcp"
plist="$h/Library/LaunchAgents/local.whatsapp-read-mcp.desktop-sync.plist"
check "data folder exists with mode 700" test "$(stat -f %Lp "$data")" = 700
check "launch agent label is generic" test -f "$plist"
check "allowlist is absent or empty" sh -c "[ ! -e '$data/allowlist.json' ] || [ \"\$(tr -d ' \n' <'$data/allowlist.json')\" = '[]' ]"
check "make was called with CGO_ENABLED=0" grep -q "make build CGO_ENABLED=0" "$WA_TEST_LOG"
check "helper install was called" grep -q "^helper install" "$WA_TEST_LOG"
check "Full Disk Access pane was opened" grep -q "open x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles" "$WA_TEST_LOG"
check "claude mcp add used project-only (local) scope and the clone path" grep -q "claude mcp add --scope local whatsapp-read -- $clone/bin/wa-mcp" "$WA_TEST_LOG"
check "install left any user-scope registration alone" sh -c "! grep -q 'mcp remove whatsapp-read -s user' '$WA_TEST_LOG' && ! grep -q 'scope user' '$WA_TEST_LOG'"
check "one MCP entry after two installs" test "$(grep -c '^whatsapp-read ' "$h/.claude-stub-servers")" = 1
check "install printed the helper path" grep -q "$clone/bin/wa-desktop-sync" "$work/install1.log"
check "desktop config keeps the other server" grep -q '"other"' "$h/Library/Application Support/Claude/claude_desktop_config.json"
check "desktop config has the new server" grep -q "$clone/bin/wa-mcp" "$h/Library/Application Support/Claude/claude_desktop_config.json"
check "settings keeps unrelated keys" grep -q '"theme"' "$h/.claude/settings.json"
check "settings has the data folder deny rule" grep -q "Edit(/$h/Library/Application Support/whatsapp-read-mcp/\*\*)" "$h/.claude/settings.json"
check "settings has the WhatsApp container deny rule" grep -q "Read(/$h/Library/Group Containers/group.net.whatsapp.WhatsApp.shared/\*\*)" "$h/.claude/settings.json"
check "media folder is not denied" sh -c "! grep -q 'media' '$h/.claude/settings.json'"
check "one desktop backup holds the original" sh -c "[ \$(ls '$h/Library/Application Support/Claude' | grep -c bak-whatsapp-read) = 1 ] && cmp -s '$work/desktop.orig' \"\$(ls '$h/Library/Application Support/Claude/'*.bak-whatsapp-read-* | head -1)\""
check "one settings backup holds the original" sh -c "[ \$(ls '$h/.claude' | grep -c bak-whatsapp-read) = 1 ] && cmp -s '$work/settings.orig' \"\$(ls '$h/.claude/'*.bak-whatsapp-read-* | head -1)\""
check "the real clone bin folder was not touched" test "$(stat -f %m "$ROOT/bin" 2>/dev/null || echo none)" = "$real_bin_mtime"

if run_uninstall "$h" "$work/empty" --yes >"$work/uninstall1.log" 2>&1; then ok "uninstall --yes exits 0"; else fail "uninstall --yes"; cat "$work/uninstall1.log"; fi
check "no launch agent after uninstall" test ! -e "$plist"
check "no data folder after uninstall" test ! -e "$data"
check "no MCP entry after uninstall" sh -c "! grep -q '^whatsapp-read ' '$h/.claude-stub-servers'"
check "desktop config lost only our server" sh -c "grep -q '\"other\"' '$h/Library/Application Support/Claude/claude_desktop_config.json' && ! grep -q wa-mcp '$h/Library/Application Support/Claude/claude_desktop_config.json'"
check "settings lost only our rules" sh -c "grep -q 'Read(//x)' '$h/.claude/settings.json' && ! grep -q whatsapp '$h/.claude/settings.json'"
check "uninstall reminds about Full Disk Access" grep -q "Full Disk Access" "$work/uninstall1.log"
if run_uninstall "$h" "$work/empty" --yes >/dev/null 2>&1; then ok "second uninstall exits 0"; else fail "second uninstall"; fi

# 2. Answering n changes no Claude config.
h2=$(new_home answers.no)
mkdir -p "$h2/Library/Application Support/Claude" "$h2/.claude"
cp "$work/desktop.orig" "$h2/Library/Application Support/Claude/claude_desktop_config.json"
cp "$work/settings.orig" "$h2/.claude/settings.json"
if run_install "$h2" "$work/no-answers" >"$work/install-no.log" 2>&1; then ok "install with n answers exits 0"; else fail "install with n answers"; cat "$work/install-no.log"; fi
check "desktop config unchanged after n" cmp -s "$work/desktop.orig" "$h2/Library/Application Support/Claude/claude_desktop_config.json"
check "settings unchanged after n" cmp -s "$work/settings.orig" "$h2/.claude/settings.json"
check "no backups after n" sh -c "[ -z \"\$(find '$h2' -name '*bak-whatsapp-read*')\" ]"
check "no MCP entry after n" test ! -e "$h2/.claude-stub-servers"
check "install printed a JSON snippet or the ask text" grep -q "whatsapp-read" "$work/install-no.log"
# An unattended run with no answers also changes nothing.
h3=$(new_home no.stdin)
mkdir -p "$h3/.claude"
cp "$work/settings.orig" "$h3/.claude/settings.json"
run_install "$h3" "$work/empty" >/dev/null 2>&1 || true
check "settings unchanged when stdin is empty" cmp -s "$work/settings.orig" "$h3/.claude/settings.json"

# Choosing "all sessions" registers at user scope; an empty answer keeps the project-only default.
h5=$(new_home scope.user)
printf 'y\n2\nn\n\n' >"$work/scope-user"
: >"$WA_TEST_LOG"
run_install "$h5" "$work/scope-user" >"$work/install-user-scope.log" 2>&1 || fail "install choosing user scope"
check "choosing 2 registers at user scope" grep -q "claude mcp add --scope user whatsapp-read -- $clone/bin/wa-mcp" "$WA_TEST_LOG"
h6=$(new_home scope.default)
printf 'y\n\nn\n\n' >"$work/scope-default"
: >"$WA_TEST_LOG"
run_install "$h6" "$work/scope-default" >"$work/install-default-scope.log" 2>&1 || fail "install with the default scope"
check "an empty answer registers at local scope" grep -q "claude mcp add --scope local whatsapp-read -- $clone/bin/wa-mcp" "$WA_TEST_LOG"

# 3. Refusals.
h4=$(new_home refusals)
if (cd "$work" && HOME="$h4" PATH="$base_path" WA_INSTALL_APP_PATH="$work/missing.app" "$clone/install.sh" --yes <"$work/empty" >"$work/no-whatsapp.log" 2>&1); then fail "install without WhatsApp should stop"; else ok "install stops without WhatsApp"; fi
check "App Store link is shown" grep -q "apps.apple.com" "$work/no-whatsapp.log"
mkdir -p "$work/oldgo"
printf '#!/bin/sh\necho "go version go1.20.1 darwin/arm64"\n' >"$work/oldgo/go"
chmod +x "$work/oldgo/go"
if (cd "$work" && HOME="$h4" PATH="$stubs:$work/oldgo:/usr/bin:/bin" WA_INSTALL_APP_PATH="$work/WhatsApp.app" "$clone/install.sh" --yes <"$work/empty" >"$work/old-go.log" 2>&1); then fail "install with old Go and no Homebrew should stop"; else ok "install stops with old Go and no Homebrew"; fi
check "Go download link is shown" grep -q "go.dev/dl" "$work/old-go.log"
if (cd "$work" && HOME="$h4" WA_TEST_ACCOUNT_HOME="$work/other-home" PATH="$base_path" WA_INSTALL_APP_PATH="$work/WhatsApp.app" "$clone/install.sh" --yes <"$work/empty" >"$work/home-mismatch.log" 2>&1); then fail "install with HOME different from the account home should stop"; else ok "install stops when HOME differs from the account home"; fi
check "nothing was installed in the refusal home" test ! -e "$h4/Library"

# 4. Static guards.
check "no sudo, tccutil or csrutil in the scripts" sh -c "! grep -v '^[[:space:]]*#' '$ROOT/install.sh' '$ROOT/uninstall.sh' | grep -E 'sudo|tccutil|csrutil'"
check "install uses no network tool" sh -c "! grep -v '^[[:space:]]*#' '$ROOT/install.sh' '$ROOT/uninstall.sh' | grep -E '\\b(curl|wget|nc)\\b'"
if command -v shellcheck >/dev/null 2>&1; then
	check "shellcheck is clean" shellcheck "$ROOT/install.sh" "$ROOT/uninstall.sh" "$ROOT"/scripts/*.sh
else
	echo "shellcheck: not run (not installed)"
fi

if [ "$failures" -ne 0 ]; then
	echo "test-install: $failures failure(s)"
	exit 1
fi
echo "test-install: all passed"
