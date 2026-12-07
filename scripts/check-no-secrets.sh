#!/bin/sh
# Scans tracked files for key, token and phone-number patterns and for copies
# of the WhatsApp Desktop database. Prints file and line only, never the match.
set -u
cd "$(dirname "$0")/.." || exit 2

found=0

# Private keys, GitHub and API tokens, international phone numbers.
patterns='-----BEGIN [A-Z ]*PRIVATE KEY-----|gh[pousr]_[A-Za-z0-9]{30,}|sk-[A-Za-z0-9]{20,}|xox[baprs]-[A-Za-z0-9-]{10,}|AKIA[0-9A-Z]{16}|(^|[^0-9A-Za-z])\+[0-9]{9,14}([^0-9]|$)'

# This script holds the patterns themselves, so it is skipped.
files=$(git ls-files | grep -v '^scripts/check-no-secrets.sh$')

if [ -n "$files" ]; then
	hits=$(printf '%s\n' "$files" | while IFS= read -r f; do
		[ -f "$f" ] || continue
		grep -I -n -E "$patterns" "$f" 2>/dev/null | cut -d: -f1 | sed "s|^|$f:|"
	done)
	if [ -n "$hits" ]; then
		echo "secret-like pattern at (file:line):"
		echo "$hits"
		found=1
	fi
fi

# Database copies must never be tracked.
dbs=$(git ls-files | grep -E '(^|/)ChatStorage\.sqlite|\.(db|sqlite[0-9]*)(-wal|-shm)?$' || true)
if [ -n "$dbs" ]; then
	echo "database file tracked:"
	echo "$dbs"
	found=1
fi

if [ "$found" -ne 0 ]; then
	exit 1
fi
echo "check-no-secrets: clean"
