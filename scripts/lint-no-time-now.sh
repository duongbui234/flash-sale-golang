#!/usr/bin/env bash
# time.Now() chỉ được phép trong internal/platform/clock. Xem Global Constraints.
set -euo pipefail
hits=$(grep -rn 'time\.Now()' --include='*.go' internal cmd \
        | grep -v '^internal/platform/clock/clock.go' \
        | grep -v '_test.go' || true)
if [ -n "$hits" ]; then
  echo "LỖI: time.Now() ngoài internal/platform/clock:"
  echo "$hits"
  exit 1
fi
echo "OK: không có time.Now() lạc chỗ"
