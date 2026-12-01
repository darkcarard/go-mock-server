#!/usr/bin/env bash
# Starts and stops a demo mock server in the background.
#
#   server.sh start [--fresh]   build, start and wait until ready
#                               (--fresh wipes the demo data directory first)
#   server.sh stop              stop it gracefully (SIGTERM)
#   server.sh restart           stop, then start on the same data
#   server.sh logs              print the server log
#
# The binary goes to docs/demo/.bin, mocks to docs/demo/.data and the log
# to docs/demo/.run/server.log. Any MOCKSERVER_* variable set in the
# environment is passed through, for example MOCKSERVER_STORAGE=memory.
set -euo pipefail

# shellcheck source=env.sh
source "$(dirname "${BASH_SOURCE[0]}")/env.sh"
unset CURL_HOME # the demo .curlrc is for the scenarios only

REPO_DIR="$(cd "$DEMO_DIR/../.." && pwd)"
BIN="$DEMO_DIR/.bin/mockserver"
RUN_DIR="$DEMO_DIR/.run"
PID_FILE="$RUN_DIR/pid"
LOG_FILE="$RUN_DIR/server.log"
export MOCKSERVER_DATA_DIR="${MOCKSERVER_DATA_DIR:-$DEMO_DIR/.data}"

running() {
	[[ -f "$PID_FILE" ]] && kill -0 "$(cat "$PID_FILE")" 2>/dev/null
}

start() {
	if running; then
		echo "mockserver is already running (pid $(cat "$PID_FILE"))" >&2
		exit 1
	fi
	if curl -s -o /dev/null "$DATA/_mockserver/healthz" 2>/dev/null; then
		echo "another server already answers on $MOCKSERVER_DATA_ADDR; stop it first" >&2
		exit 1
	fi
	if [[ "${1:-}" == "--fresh" ]]; then
		rm -rf "$MOCKSERVER_DATA_DIR"
	fi
	mkdir -p "$RUN_DIR" "$(dirname "$BIN")"
	(cd "$REPO_DIR" && go build -o "$BIN" ./cmd/mockserver)

	"$BIN" 2>>"$LOG_FILE" &
	echo $! >"$PID_FILE"

	for _ in $(seq 100); do
		if ! running; then
			echo "mockserver exited during startup; see $LOG_FILE" >&2
			tail -n 5 "$LOG_FILE" >&2
			exit 1
		fi
		if curl -sf "$DATA/_mockserver/readyz" >/dev/null 2>&1 && running; then
			local mocks
			mocks="$(grep '"msg":"storage loaded"' "$LOG_FILE" | tail -n 1 | sed -E 's/.*"mocks":([0-9]+).*/\1/' || true)"
			echo "mockserver ready (mocks loaded: ${mocks:-?})"
			return
		fi
		sleep 0.1
	done
	echo "mockserver did not become ready in 10 s; see $LOG_FILE" >&2
	exit 1
}

stop() {
	if ! running; then
		rm -f "$PID_FILE"
		return
	fi
	local pid
	pid="$(cat "$PID_FILE")"
	kill -TERM "$pid"
	for _ in $(seq 150); do
		if ! kill -0 "$pid" 2>/dev/null; then
			rm -f "$PID_FILE"
			echo "mockserver stopped"
			return
		fi
		sleep 0.1
	done
	echo "mockserver (pid $pid) did not stop in 15 s" >&2
	exit 1
}

case "${1:-}" in
start) start "${2:-}" ;;
stop) stop ;;
restart) stop && start ;;
logs) cat "$LOG_FILE" ;;
*)
	echo "usage: $0 start [--fresh] | stop | restart | logs" >&2
	exit 2
	;;
esac
