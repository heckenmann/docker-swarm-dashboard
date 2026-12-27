#!/usr/bin/env bash
# Start one API process, validate its HTTP readiness, and reap it on exit.
set -euo pipefail

if (( $# < 2 )); then
  echo "Usage: $0 HEALTH_URL COMMAND [ARG ...]" >&2
  exit 2
fi
url=$1
shift
timeout_seconds=${API_READINESS_TIMEOUT_SECONDS:-60}
if [[ ! $timeout_seconds =~ ^[1-9][0-9]{0,2}$ ]]; then
  echo "API_READINESS_TIMEOUT_SECONDS must be an integer from 1 to 999." >&2
  exit 2
fi

scratch=$(mktemp -d)
pid=
cleanup() {
  local result=$?
  local attempt

  trap '' INT TERM
  if [[ -n $pid ]]; then
    if kill -TERM "$pid" 2>/dev/null; then
      # Don't let an application that ignores TERM hold the runner indefinitely.
      for (( attempt = 0; attempt < 20; attempt++ )); do
        kill -0 "$pid" 2>/dev/null || break
        sleep 0.1
      done
      kill -KILL "$pid" 2>/dev/null || true
    fi
    wait "$pid" 2>/dev/null || true
  fi
  if (( result != 0 )) && [[ -s $scratch/application.log ]]; then
    echo "Application log (last 100 lines):" >&2
    tail -n 100 -- "$scratch/application.log" >&2
  fi
  rm -f -- "$scratch/application.log" "$scratch/body" "$scratch/expected"
  rmdir -- "$scratch"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

printf 'OK' > "$scratch/expected"
"$@" > "$scratch/application.log" 2>&1 &
pid=$!
deadline=$((SECONDS + timeout_seconds))

check_process() {
  local status=0
  if ! kill -0 "$pid" 2>/dev/null; then
    wait "$pid" || status=$?
    pid=
    echo "Application exited before becoming ready (exit code $status)." >&2
    exit 1
  fi
}

while (( SECONDS < deadline )); do
  check_process
  remaining=$((deadline - SECONDS))
  # A single slow request must not outlast the remaining startup budget.
  (( remaining > 0 )) || break
  request_timeout=$((remaining < 2 ? remaining : 2))
  if status=$(curl --disable --silent --noproxy '*' --max-time "$request_timeout" \
      --max-filesize 2 --output "$scratch/body" --write-out '%{http_code}' -- "$url") &&
     [[ $status == 2[0-9][0-9] ]] && cmp -s -- "$scratch/expected" "$scratch/body"; then
    check_process
    echo "API is ready."
    exit 0
  fi
  check_process
  if (( SECONDS < deadline )); then
    sleep 0.2
  fi
done

check_process
echo "API did not return HTTP 2xx with body OK within ${timeout_seconds}s." >&2
exit 1
