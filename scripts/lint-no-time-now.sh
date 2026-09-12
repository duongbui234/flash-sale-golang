#!/usr/bin/env bash
# time.Now() chỉ được phép trong internal/platform/clock. Xem Global Constraints.
set -euo pipefail

# Build grep search paths from directories that actually exist
dirs_to_search=()
for d in internal cmd; do
  [ -d "$d" ] && dirs_to_search+=("$d")
done

if [ ${#dirs_to_search[@]} -eq 0 ]; then
  echo "OK: không có time.Now() lạc chỗ"
  exit 0
fi

hits=$(grep -rn 'time\.Now()' --include='*.go' "${dirs_to_search[@]}" \
        | grep -v '^internal/platform/clock/clock.go' \
        | grep -v '_test.go' || true)
if [ -n "$hits" ]; then
  echo "LỖI: time.Now() ngoài internal/platform/clock:"
  echo "$hits"
  exit 1
fi
echo "OK: không có time.Now() lạc chỗ"
