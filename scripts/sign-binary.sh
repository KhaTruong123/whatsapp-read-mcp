#!/bin/sh
# Usage: sign-binary.sh BINARY IDENTIFIER
# Signs BINARY ad hoc with the hardened runtime. Without the hardened runtime,
# macOS lets a process that starts the program add DYLD_INSERT_LIBRARIES, which
# runs foreign code inside the program, and the Full Disk Access grant would
# cover that code. A fixed IDENTIFIER and no timestamp keep the signature the
# same for the same bytes, so replace-if-changed.sh can still tell "unchanged".
# Re-signing changes the code identity, so grant Full Disk Access after the
# final build.
set -eu
[ "$#" -eq 2 ] || { echo "usage: $0 BINARY IDENTIFIER" >&2; exit 2; }
codesign -s - -i "$2" -o runtime -f "$1"
