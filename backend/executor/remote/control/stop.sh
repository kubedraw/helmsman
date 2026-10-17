#!/bin/bash
set -euo pipefail
umask 077
run="/var/lib/helmsman/jobs/$1/control/$2"
install -d -m 0700 "$run"
touch "$run/cancel"
# The wrapper writes exit only after all children stopped, or before launching any payload.
if [[ -f "$run/exit" ]]; then
 read -r code < "$run/exit"
 if [[ "$code" =~ ^[0-9]+$ && "$code" -le 255 ]]; then printf 'STOPPED\n'; exit 0; fi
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
active_group() {
 local found pgid state
 while read -r found pgid state; do
  [[ "$pgid" != "$pid" || "$state" == Z* ]] || return 0
 done < <(ps -e -o pid= -o pgid= -o stat=)
 return 1
}
same_leader() {
 [[ -r "/proc/$pid/stat" ]] || return 1
 local record remainder state parent group session tty tpgid flags minflt cminflt majflt cmajflt utime stime cutime cstime priority nice threads itreal start rest
 read -r record < "/proc/$pid/stat" || return 1
 remainder="${record##*) }"
 read -r state parent group session tty tpgid flags minflt cminflt majflt cmajflt utime stime cutime cstime priority nice threads itreal start rest <<< "$remainder"
 [[ "$group" == "$pid" && "$start" == "$expected" ]]
}
if ! active_group; then printf 'STOPPED\n'; exit 0; fi
same_leader || exit 3
kill -TERM -- "-$pid" || true
for i in {1..50}; do
 if ! active_group; then printf 'STOPPED\n'; exit 0; fi
 sleep 0.1
done
# Never kill a reused PID or an unidentifiable group.
same_leader || exit 3
kill -KILL -- "-$pid" || true
for i in {1..50}; do
 if ! active_group; then printf 'STOPPED\n'; exit 0; fi
 sleep 0.1
done
exit 3
