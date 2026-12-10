#!/bin/sh
# PostToolUse hook: format a Go file right after an agent edits it, so formatting never fails `make check`.
file=$(jq -r '.tool_input.file_path // empty')
case "$file" in
  *.go) ;;
  *) exit 0 ;;
esac
[ -f "$file" ] || exit 0
if command -v goimports >/dev/null 2>&1; then
  goimports -w "$file"
elif [ -x "$HOME/go/bin/goimports" ]; then
  "$HOME/go/bin/goimports" -w "$file"
else
  gofmt -w "$file"
fi
