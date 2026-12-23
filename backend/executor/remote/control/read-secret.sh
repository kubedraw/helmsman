set -euo pipefail
workspace_open "$1" existing
bundle="$base/bundle"
workspace_directory "$bundle" private existing
file="$bundle/$2"
workspace_regular_file "$file"
[[ "$(stat -c '%a' -- "$file")" == 600 ]]
cat -- "$file"
