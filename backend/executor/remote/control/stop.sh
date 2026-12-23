#!/bin/bash
set -euo pipefail
umask 077
workspace_open "$1" create
[[ "$2" =~ ^[a-zA-Z0-9_-]+$ ]] || exit 3
workspace_directory "$base/control" private create
run="$base/control/$2"
workspace_directory "$run" private create
workspace_check_tree "$run"
touch "$run/cancel"
# The wrapper writes exit only after all children stopped, or before launching any payload.
if [[ -f "$run/exit" ]]; then
 read -r code < "$run/exit"
 if [[ "$code" =~ ^(0|[1-9][0-9]{0,2})$ && "$code" -le 255 ]]; then printf 'STOPPED %s\n' "$code"; exit 0; fi
fi
# A future attempt cannot pass the sticky cancellation guard.
if [[ ! -f "$run/pid" ]]; then printf 'STOPPED\n'; exit 0; fi
for i in {1..50}; do
 [[ -f "$run/start" ]] && break
 sleep 0.1
done
[[ -f "$run/start" ]] || exit 3
read -r pid < "$run/pid"; read -r expected < "$run/start"
[[ "$pid" =~ ^[0-9]+$ && "$expected" =~ ^[0-9]+$ ]] || exit 3
group_stopped() {
 local listing found pgid state
 listing=$(ps -e -o pid= -o pgid= -o stat=) || exit 3
 [[ -n "$listing" ]] || exit 3
 while read -r found pgid state; do
  [[ "$found" =~ ^[0-9]+$ && "$pgid" =~ ^[0-9]+$ && "$state" =~ ^[A-Za-z] ]] || exit 3
  [[ "$pgid" != "$pid" || "$state" == Z* ]] || return 1
 done <<< "$listing"
 return 0
}
same_leader() {
 [[ -r "/proc/$pid/stat" ]] || return 1
 local record remainder state parent group session tty tpgid flags minflt cminflt majflt cmajflt utime stime cutime cstime priority nice threads itreal start rest
 read -r record < "/proc/$pid/stat" || return 1
 remainder="${record##*) }"
 read -r state parent group session tty tpgid flags minflt cminflt majflt cmajflt utime stime cutime cstime priority nice threads itreal start rest <<< "$remainder"
 [[ "$group" == "$pid" && "$start" == "$expected" ]]
}
if group_stopped; then printf 'STOPPED\n'; exit 0; fi
same_leader || exit 3
kill -TERM -- "-$pid" || true
for i in {1..50}; do
 if group_stopped; then printf 'STOPPED\n'; exit 0; fi
 sleep 0.1
done
# Never kill a reused PID or an unidentifiable group.
same_leader || exit 3
kill -KILL -- "-$pid" || true
for i in {1..50}; do
 if group_stopped; then printf 'STOPPED\n'; exit 0; fi
 sleep 0.1
done
exit 3
