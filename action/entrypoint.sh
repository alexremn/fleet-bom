#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# Runs fleet-bom for the composite action in ../action.yml, which sets every
# FLEET_BOM_* variable. Exits with the exit code of the scan.
#
# Has to work with bash 3.2 (macOS runners): no mapfile, and no expansion of an
# empty array under `set -u`.
set -euo pipefail

fail() {
  echo "exit-code=1" >>"$GITHUB_OUTPUT"
  echo "::error title=fleet-bom::$1"
  exit 1
}

# add_lines <flag> <value>: appends every non-blank line of the value to the
# array args as one argument, after the flag unless that is empty.
add_lines() {
  local line
  while IFS= read -r line; do
    line=${line%$'\r'}
    [[ $line =~ [^[:space:]] ]] || continue
    if [ -n "$1" ]; then args+=("$1"); fi
    args+=("$line")
  done <<<"$2"
}

# read_single <input> <value>: sets REPLY to the only non-blank line of the value.
read_single() {
  local args=()
  add_lines "" "$2"
  [ "${#args[@]}" -le 1 ] || fail "input '$1' takes a single line"
  REPLY=${args[0]-}
}

work_dir=$RUNNER_TEMP/fleet-bom
mkdir -p "$work_dir" || fail "cannot create $work_dir"

read_single binary "$FLEET_BOM_BINARY"
binary=$REPLY
if [ -n "$binary" ]; then
  # Without a slash bash would look the name up on PATH.
  case $binary in */*) ;; *) binary=./$binary ;; esac
  if [ ! -f "$binary" ] || [ ! -x "$binary" ]; then
    fail "input 'binary' does not name an executable file: $binary"
  fi
else
  hint="run actions/setup-go before this action, or set the input 'binary' to an existing fleet-bom executable"
  command -v go >/dev/null || fail "Go is not installed on this runner: $hint"
  binary=$work_dir/fleet-bom
  # The action's own checkout, at the ref the caller pinned; never the workspace.
  # GOTOOLCHAIN: actions/setup-go and the golang images set it to "local", which
  # fails when the caller's Go is older than the one go.mod asks for.
  CGO_ENABLED=0 GOFLAGS=-mod=readonly GOWORK=off GOTOOLCHAIN=auto \
    go build -C "$GITHUB_ACTION_PATH" -trimpath -o "$binary" ./cmd/fleet-bom ||
    fail "could not build fleet-bom, see the output of go above: $hint"
fi

read_single sarif-file "$FLEET_BOM_SARIF_FILE"
sarif_file=${REPLY:-$work_dir/fleet-bom.sarif}
mkdir -p "$(dirname -- "$sarif_file")" || fail "cannot create the directory of $sarif_file"

args=()
add_lines --catalog "$FLEET_BOM_CATALOG"
read_single only "$FLEET_BOM_ONLY"
if [ -n "$REPLY" ]; then args+=(--only "$REPLY"); fi
read_single severity "$FLEET_BOM_SEVERITY"
if [ -n "$REPLY" ]; then args+=(--severity "$REPLY"); fi
read_single fail-on "$FLEET_BOM_FAIL_ON"
if [ -n "$REPLY" ]; then args+=(--fail-on "$REPLY"); fi
read_single ignore-file "$FLEET_BOM_IGNORE_FILE"
if [ -n "$REPLY" ]; then args+=(--ignore-file "$REPLY"); fi
args+=(--)
flag_count=${#args[@]}
add_lines "" "$FLEET_BOM_PATHS"
if [ "${#args[@]}" -eq "$flag_count" ]; then args+=(.); fi

scan() {
  "$binary" scan -o "$1" "${args[@]}"
}

# Warnings quote scanned files, and the runner executes workflow commands found
# in the log, so commands are off while the scan prints them. They go to stdout
# to stay between the two marker lines.
resume_token=fleet-bom-$RANDOM$RANDOM$RANDOM$RANDOM
exit_code=0
echo "::stop-commands::$resume_token"
# shellcheck disable=SC2069 # stderr to the log, stdout to the file: as intended
scan sarif 2>&1 >"$sarif_file" || exit_code=$?
echo "::$resume_token::"

{
  echo "exit-code=$exit_code"
  # Empty when the scan could not start, for example because of a broken rule.
  if [ -s "$sarif_file" ]; then echo "sarif-file=$sarif_file"; fi
} >>"$GITHUB_OUTPUT"

# The same scan in other formats. The first run already printed the warnings
# and decided the exit code.
if [ "$FLEET_BOM_SUMMARY" != false ]; then
  summary=$work_dir/summary.md
  scan markdown 2>/dev/null >"$summary" || true
  # GitHub drops a summary of more than 1 MiB as a whole. sed removes the line
  # that the cut leaves half.
  if [ "$(wc -c <"$summary")" -gt 1000000 ]; then
    head -c 1000000 "$summary" | sed '$d'
    printf '\nThe report is cut here: it is too long for a job summary. The SARIF report has all findings.\n'
  else
    cat "$summary"
  fi >>"$GITHUB_STEP_SUMMARY"
fi
if [ "$FLEET_BOM_ANNOTATIONS" != false ]; then
  scan github 2>/dev/null || true
fi

exit "$exit_code"
