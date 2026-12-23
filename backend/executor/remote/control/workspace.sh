# Shared guards for the root-owned job workspace on a Linux host.
workspace_check_directory() {
 local directory="$1" access="$2" metadata mode
 [[ -d "$directory" && ! -L "$directory" ]] || return 1
 metadata=$(stat -c '%u:%a' -- "$directory") || return 1
 [[ "$metadata" =~ ^0:([0-7]{3,4})$ ]] || return 1
 mode=${BASH_REMATCH[1]}
 if [[ "$access" == private ]]; then
  [[ "$mode" == 700 ]]
 else
  (( (8#$mode & 0500) == 0500 && (8#$mode & 0022) == 0 ))
 fi
}

workspace_directory() {
 local directory="$1" access="$2" policy="$3"
 if [[ ! -e "$directory" && ! -L "$directory" ]]; then
  [[ "$policy" == create ]] || return 1
  mkdir -m 0700 -- "$directory" 2>/dev/null || [[ -d "$directory" ]] || return 1
 fi
 workspace_check_directory "$directory" "$access" || return 1
}

workspace_open() {
 local job="$1" policy="$2" directory
 [[ "$job" =~ ^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$ ]] || return 1
 for directory in / /var /var/lib; do
  workspace_check_directory "$directory" shared || return 1
 done
 for directory in /var/lib/helmsman /var/lib/helmsman/jobs; do
  workspace_directory "$directory" shared "$policy" || return 1
 done
 base="/var/lib/helmsman/jobs/$job"
 workspace_directory "$base" private "$policy" || return 1
}

workspace_check_tree() {
 local unsafe
 unsafe=$(find "$1" -mindepth 1 \( ! -uid 0 -o -perm /022 -o ! \( -type f -o -type d \) -o \( -type f -links +1 \) \) -print -quit) || return 1
 [[ -z "$unsafe" ]]
}

workspace_regular_file() {
 local file="$1" resolved metadata mode
 [[ -f "$file" && ! -L "$file" ]] || return 1
 resolved=$(realpath -- "$file") || return 1
 [[ "$resolved" == "$file" ]] || return 1
 metadata=$(stat -c '%u:%a:%h' -- "$file") || return 1
 [[ "$metadata" =~ ^0:([0-7]{3,4}):1$ ]] || return 1
 mode=${BASH_REMATCH[1]}
 (( (8#$mode & 0022) == 0 ))
}
