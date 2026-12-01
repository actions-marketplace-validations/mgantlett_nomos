#!/usr/bin/env bash
set -e

EVENT="${1:-pre-tool}"

if [ -n "${GOBIN:-}" ] && [ -x "${GOBIN}/nomos" ]; then
    exec "${GOBIN}/nomos" hook "${EVENT}"
elif [ -x "${HOME}/go/bin/nomos" ]; then
    exec "${HOME}/go/bin/nomos" hook "${EVENT}"
elif command -v nomos >/dev/null 2>&1; then
    exec nomos hook "${EVENT}"
elif [ -x "${NOMOS_HOME:-$HOME/.nomos}/bin/nomos" ]; then
    exec "${NOMOS_HOME:-$HOME/.nomos}/bin/nomos" hook "${EVENT}"
elif [ -x "${HOME}/.local/bin/nomos" ]; then
    exec "${HOME}/.local/bin/nomos" hook "${EVENT}"
fi

if [ "${EVENT}" = "pre-tool" ]; then
    echo '{"decision": "allow"}'
else
    echo "{}"
fi
