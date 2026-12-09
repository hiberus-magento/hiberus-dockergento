#!/usr/bin/env bash
#
# bin/run and generate_completion.sh are what a 1.x installation runs: its link points at
# ~/hm/bin/run, and its `hm update` is a git pull followed by ./generate_completion.sh. Once main
# is 2.0, that pull lands on these two shims, which say how to install hm 2 or go back to 1.x
# instead of leaving a dangling link.
#
source "$(dirname "${BASH_SOURCE[0]}")/../lib/assert.sh"

ROOT="$HM_TEST_PROJECT_ROOT"

OUT=$("$ROOT/bin/run" magento cache:clean 2>&1)
STATUS=$?

test_case "bin/run fails, whatever it is asked"
assert_equals "1" "$STATUS"

test_case "bin/run says how to install hm 2 and how to go back to 1.x"
assert_contains "$OUT" "install.sh | bash"
assert_contains "$OUT" "checkout 1.5.1"

OUT=$("$ROOT/generate_completion.sh" 2>&1)
STATUS=$?

test_case "generate_completion.sh lets the 1.x update finish, and says the same"
assert_equals "0" "$STATUS"
assert_contains "$OUT" "install.sh | bash"

test_case "both are marked as the migration shim, which the installer reads"
assert_contains "$(cat "$ROOT/bin/run")" "hm-migration-shim"
assert_contains "$(cat "$ROOT/generate_completion.sh")" "hm-migration-shim"

# Run the way a 1.x installation runs it: through the link /usr/local/bin/hm. The checkout it
# names, in the command that goes back to 1.x, is the one the link points into
LINKS="$(mktemp -d)"
ln -s "$ROOT/bin/run" "$LINKS/hm"
OUT=$("$LINKS/hm" --version 2>&1)

test_case "through a link, bin/run names its own checkout, not the link's directory"
assert_contains "$OUT" "git -C \"$ROOT\" checkout 1.5.1"
rm -rf "$LINKS"

echo "RESULT $HM_TESTS_RUN $HM_TESTS_FAILED"
