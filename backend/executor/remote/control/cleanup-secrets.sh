set -euo pipefail
workspace_open "$1" existing
bundle="$base/bundle"
workspace_directory "$bundle" private existing
workspace_check_tree "$bundle"
for directory in "$bundle/secrets" "$bundle/state"; do
 if [[ -e "$directory" ]]; then
  workspace_check_directory "$directory" shared || exit 1
 fi
done
rm -rf -- "$bundle/secrets" "$bundle/state"
