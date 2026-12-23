set -euo pipefail
umask 077
workspace_open "$1" create
bundle="$base/bundle"
workspace_directory "$bundle" private create
workspace_check_tree "$bundle"
tar --extract --file=- --directory="$bundle" --no-same-owner --same-permissions --keep-old-files
