#!/bin/sh
# Usage: check-no-personal-data.sh [--history | --self-test]
# Fails when the repository holds the maker's name, a home path, a phone number,
# or a term from the ignored local file .personal-data-terms
# (one term per line, case-insensitive, missing file allowed). Company names live
# only in that local file, never in a tracked file. The LICENSE file is skipped:
# it names the copyright holder on purpose. Prints file and line (or commit and file)
# only, never the text that matched. The module path of this repository is the
# one allowed mention of the account name.
#   (no flag)    scan tracked and new, not ignored, files
#   --history    also scan every line ever added or removed in git history.
#                It reports every hit, including old commits whose hits were
#                reviewed and are known and allowed (the maker's name in early
#                tool texts, an old scanner line). Read the list, do not expect
#                exit 0 on this repository. The normal scan and make check do
#                not run it.
#   --self-test  prove the scan fails on a planted file and passes on a clean one
set -u

# Lower-case ERE. The VN phone pattern is a leading 0, a digit 3-9, then 8 digits.
# One character of each word sits in a bracket so this file does not match itself.
patterns='khatruon[g]|kha tru[o]ng|/user[s]/[^$]|\+8[4]|kelvi[n]|(^|[^0-9a-z])0[3-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]([^0-9]|$)'
terms_file=.personal-data-terms
module_path='github.com/KhaTruong123/whatsapp-read-mcp'
self=scripts/check-no-personal-data.sh

# Append each local term, regex-escaped, to the pattern list.
load_local_terms() {
	[ -f "$terms_file" ] || return 0
	extra=$(tr '[:upper:]' '[:lower:]' <"$terms_file" | sed -e 's/[[:space:]]*$//' -e '/^$/d' -e '/^#/d' |
		sed 's/[][\.*^$+?(){}|\/]/\\&/g' | paste -sd'|' -)
	[ -z "$extra" ] || patterns="$patterns|$extra"
}

scan_tree() {
	found=0
	files=$(git ls-files --cached --others --exclude-standard | grep -v -e "^$terms_file\$" -e '^LICENSE$')
	[ -n "$files" ] || { echo "check-no-personal-data: no files"; return 0; }
	hits=$(printf '%s\n' "$files" | while IFS= read -r f; do
		[ -f "$f" ] || continue
		grep -I -n '' "$f" 2>/dev/null | sed "s|$module_path||g" | tr '[:upper:]' '[:lower:]' |
			grep -E "$patterns" | cut -d: -f1 | sed "s|^|$f:|"
	done)
	if [ -n "$hits" ]; then
		echo "personal data pattern in tree at (file:line):"
		echo "$hits"
		found=1
	fi
	return "$found"
}

scan_history() {
	hits=$(git log -p --all --no-color -- . 2>/dev/null | sed "s|$module_path||g" |
		PAT="$patterns" awk '
			/^commit [0-9a-f]+/ { commit = substr($2, 1, 10); next }
			/^\+\+\+ / || /^--- / { file = substr($0, 7); next }
			/^[+-]/ { line = tolower(substr($0, 2)); if (line ~ ENVIRON["PAT"]) { n[commit " " file]++ } }
			END { for (k in n) print k, n[k] }' | sort)
	if [ -n "$hits" ]; then
		echo "personal data pattern in history at (commit file changed-lines):"
		echo "$hits"
		echo "note: history mode reports known allowed hits from old commits too; compare the list with the reviewed one"
		return 1
	fi
	echo "history: clean"
	return 0
}

# Author names and emails are commit metadata, not content. They are listed so a
# person can decide whether the history is safe to share.
note_authors() {
	n=$(git log --all --format='%an <%ae>' | sort -u | wc -l | tr -d ' ')
	echo "note: git history has $n distinct author identities (names and emails are not scanned)"
}

self_test() {
	tmp=$(mktemp -d) || exit 2
	trap 'rm -rf "$tmp"' EXIT
	cd "$tmp" || exit 2
	git init -q . && mkdir scripts && cp "$ROOT/$self" "$self"
	printf 'plain text\nmodule %s\n' "$module_path" >clean.txt
	git add . && git -c user.name=t -c user.email=t@example.invalid commit -q -m clean
	sh "$self" >/dev/null || { echo "self-test failed: clean tree rejected"; exit 1; }
	# Pieces are split so this file never contains the synthetic text it plants.
	p1=One p2='(c)' p3=/ p4=45678 p6=one p7=4
	printf '%s\n' "Synthetic-Term-${p1}" '# comment' '' "a.b${p2}" >"$terms_file"
	for planted in "/Users${p3}someone/x" "call 09123${p4}" "Acme synthetic-term-${p6} ltd" "x a.b${p2} y" "tel +8${p7}91234567"; do
		printf '%s\n' "$planted" >planted.txt
		if sh "$self" >/dev/null; then echo "self-test failed: planted text accepted: $planted"; exit 1; fi
	done
	printf 'ax%s\n' 'b(c)' >planted.txt
	sh "$self" >/dev/null || { echo "self-test failed: local term treated as regex"; exit 1; }
	rm planted.txt "$terms_file"
	printf 'secret /Users%ssomeone\n' / >old.txt && git add old.txt &&
		git -c user.name=t -c user.email=t@example.invalid commit -q -m add &&
		git rm -q old.txt && git -c user.name=t -c user.email=t@example.invalid commit -q -m remove
	if sh "$self" --history >/dev/null; then echo "self-test failed: history hit accepted"; exit 1; fi
	echo "check-no-personal-data: self-test passed"
}

ROOT=$(cd "$(dirname "$0")/.." && pwd)
if [ "${1:-}" = "--self-test" ]; then self_test; exit $?; fi
cd "$ROOT" || exit 2
load_local_terms
status=0
scan_tree || status=1
if [ "${1:-}" = "--history" ]; then
	scan_history || status=1
	note_authors
fi
[ "$status" -eq 0 ] && echo "check-no-personal-data: clean"
exit "$status"
