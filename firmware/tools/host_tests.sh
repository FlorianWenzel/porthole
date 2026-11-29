#!/bin/sh
# Runs the tests of the firmware's hardware-free parts on this computer.
# (`cargo test` does not work here: the project only builds for the chip.)
# Usage: tools/host_tests.sh
set -e
cd "$(dirname "$0")/.."
OUT="$(mktemp -d)"
for module in store web ws hotspot; do
  printf 'extern crate alloc;\n#[path = "%s/src/%s.rs"]\nmod %s;\n' "$PWD" "$module" "$module" > "$OUT/$module.rs"
  rustc --edition 2024 --test "$OUT/$module.rs" -o "$OUT/$module" 2>&1 | grep -E "^error" -A8 || true
  echo "== $module"
  "$OUT/$module" | tail -2
done
rm -rf "$OUT"
