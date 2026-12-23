#!/bin/bash
set -euo pipefail
umask 077
workspace_open "$1" existing
[[ "$2" =~ ^[a-zA-Z0-9_-]+$ ]] || exit 76
run="$base/control/$2"
bundle="$base/bundle"
script="$3"
workspace_directory "$bundle" private existing
workspace_regular_file "$bundle/$script"
workspace_directory "$base/control" private create
# An attempt is never automatically repeated. Cancellation may create this directory first.
mkdir -m 0700 "$run" || exit 75
exec setsid --wait /bin/bash -c '
 set -uo pipefail
 run="$1"; bundle="$2"; script="$3"
 cancelled=0
 trap "cancelled=1" TERM HUP
 printf "%s\n" "$$" > "$run/pid" || exit 76
 read -r stat < "/proc/$$/stat" || exit 76
 read -r state parent group session tty tpgid flags minflt cminflt majflt cmajflt utime stime cutime cstime priority nice threads itreal start rest <<< "${stat##*) }" || exit 76
 [[ "$start" =~ ^[0-9]+$ ]] || exit 76
 printf "%s\n" "$start" > "$run/start" || exit 76
 if [[ -f "$run/cancel" ]]; then printf "143\n" > "$run/exit" || exit 76; exit 143; fi
 cd "$bundle" || exit 76
 /bin/bash "$script" &
 child=$!
 wait "$child"; code=$?
 # Keep the group leader alive until all commands in its group have stopped.
 active_children() {
  local listing pid pgid state
  listing=$(setsid ps -e -o pid= -o pgid= -o stat=) || return 2
  [[ -n "$listing" ]] || return 2
  while read -r pid pgid state; do
   [[ "$pid" =~ ^[0-9]+$ && "$pgid" =~ ^[0-9]+$ && "$state" =~ ^[A-Za-z] ]] || return 2
   [[ "$pid" == "$$" || "$pgid" != "$$" || "$state" == Z* ]] || return 0
  done <<< "$listing"
  return 1
 }
 while true; do
  if active_children; then
   sleep 0.1
  else
   result=$?
   [[ "$result" == 1 ]] || exit 76
   break
  fi
 done
 if [[ "$cancelled" == 1 ]]; then code=143; fi
 printf "%s\n" "$code" > "$run/exit" || exit 76
 exit "$code"
' helmsman "$run" "$bundle" "$script"
