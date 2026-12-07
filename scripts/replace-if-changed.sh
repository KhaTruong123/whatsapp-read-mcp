#!/bin/sh
# Usage: replace-if-changed.sh CANDIDATE DEST
# Moves CANDIDATE to DEST only when DEST is missing or its bytes differ. The
# Full Disk Access grant is tied to the helper binary, so an unchanged helper
# must keep the same file; a needless rewrite could make macOS ask again.
set -eu
[ "$#" -eq 2 ] || { echo "usage: $0 CANDIDATE DEST" >&2; exit 2; }
candidate=$1
dest=$2
if [ -f "$dest" ] && cmp -s "$candidate" "$dest"; then
	rm -f "$candidate"
	exit 0
fi
chmod 755 "$candidate"
mv -f "$candidate" "$dest"
