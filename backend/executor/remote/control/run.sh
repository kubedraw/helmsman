#!/bin/bash
set -euo pipefail
umask 077
base="/var/lib/helmsman/jobs/$1"
run="$base/control/$2"
bundle="$base/bundle"
script="$3"
install -d -m 0700 "$base/control"
# An attempt is never automatically repeated. Cancellation may create this directory first.
mkdir -m 0700 "$run" || exit 75
exec setsid --wait /bin/bash -c '
 set -uo pipefail
 run="$1"; bundle="$2"; script="$3"
 cancelled=0
 trap "cancelled=1" TERM HUP
 printf "%s\n" "$$" > "$run/pid"
 read -r stat < "/proc/$$/stat"
 read -r state parent group session tty tpgid flags minflt cminflt majflt cmajflt utime stime cutime cstime priority nice threads itreal start rest <<< "${stat##*) }"
 printf "%s\n" "$start" > "$run/start"
 if [[ -f "$run/cancel" ]]; then printf "143\n" > "$run/exit"; exit 143; fi
 cd "$bundle"
 /bin/bash "$script" &
 child=$!
 wait "$child"; code=$?
 # Keep the group leader alive until all commands in its group have stopped.
 active_children() {
  local pid pgid state
  while read -r pid pgid state; do
   [[ "$pid" == "$$" || "$pgid" != "$$" || "$state" == Z* ]] || return 0
  done < <(setsid ps -e -o pid= -o pgid= -o stat=)
  return 1
 }
 while active_children; do sleep 0.1; done
 if [[ "$cancelled" == 1 ]]; then code=143; fi
 printf "%s\n" "$code" > "$run/exit"
 exit "$code"
' helmsman "$run" "$bundle" "$script"
