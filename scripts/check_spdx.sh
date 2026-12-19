#!/bin/sh
# SPDX-License-Identifier: Apache-2.0
#
# Fails when LICENSE is missing or a Go file does not start with the SPDX line.
# Uses find, not git ls-files, so that files that are not committed yet count.
set -eu

cd "$(dirname "$0")/.."

want='// SPDX-License-Identifier: Apache-2.0'

if [ ! -s LICENSE ]; then
	echo "LICENSE is missing or empty" >&2
	exit 1
fi

missing=$(find . -type f -name '*.go' -not -path './.git/*' \
	-exec awk -v want="$want" 'FNR == 1 && $0 != want { print FILENAME }' {} +)
empty=$(find . -type f -name '*.go' -not -path './.git/*' -size 0)

if [ -n "$missing$empty" ]; then
	echo "missing SPDX line ($want):" >&2
	printf '%s\n%s\n' "$missing" "$empty" >&2
	exit 1
fi
