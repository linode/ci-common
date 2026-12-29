#!/usr/bin/env bash
set -euo pipefail

if [[ $# -gt 1 || ($# -eq 1 && -z ${1:-}) ]]; then
	printf 'Usage: LINODEGO_PATH=/path/to/linodego %s [TEST_PATTERN]\n' "$0" >&2
	exit 2
fi

if [[ -z ${LINODEGO_PATH:-} || ! -f $LINODEGO_PATH/go.mod || ! -d $LINODEGO_PATH/test/integration ]]; then
	printf 'LINODEGO_PATH must point to a linodego checkout containing test/integration\n' >&2
	exit 2
fi

script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
repo_root=$(cd -- "$script_dir/../../../.." && pwd -P)
linodego_path=$(cd -- "$LINODEGO_PATH" && pwd -P)
volume_tests=$linodego_path/test/integration/volumes_test.go
if [[ $# -eq 1 ]]; then
	test_pattern=$1
else
	if [[ ! -f $volume_tests || ! -r $volume_tests ]]; then
		printf 'Cannot read upstream volume tests: %s\n' "$volume_tests" >&2
		exit 1
	fi
	test_names=$(sed -nE 's/^func[[:space:]]+(Test[A-Z][[:alnum:]_]*)[[:space:]]*\(.*/\1/p' "$volume_tests")
	if [[ -z $test_names ]]; then
		printf 'No test functions found in %s\n' "$volume_tests" >&2
		exit 1
	fi
	test_pattern="^($(printf '%s\n' "$test_names" | paste -sd '|' -))$"
fi
tmpdir=$(mktemp -d "${TMPDIR:-/tmp}/fakelinode-integration.XXXXXX")
adapter_pid=

cleanup() {
	if [[ -n $adapter_pid ]]; then
		if kill -0 "$adapter_pid" 2>/dev/null; then
			kill "$adapter_pid"
		fi
		wait "$adapter_pid" 2>/dev/null || :
	fi
	rm -f -- "$tmpdir/adapter" "$tmpdir/adapter.log" "$tmpdir/test.log"
	rmdir -- "$tmpdir"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

(cd -- "$repo_root" && go build -o "$tmpdir/adapter" ./testing/fakes/fakelinode/integration)
"$tmpdir/adapter" -listen 127.0.0.1:0 >"$tmpdir/adapter.log" 2>&1 &
adapter_pid=$!

address=
for ((attempt = 0; attempt < 100; attempt++)); do
	if ! kill -0 "$adapter_pid" 2>/dev/null; then
		printf 'The fake API stopped before becoming ready:\n' >&2
		cat "$tmpdir/adapter.log" >&2
		exit 1
	fi
	address=$(sed -n 's/^.*fake Linode API listening on \(127\.0\.0\.1:[0-9][0-9]*\)$/\1/p' "$tmpdir/adapter.log")
	if [[ -n $address ]] && curl --noproxy '*' --fail --silent --max-time 1 "http://$address/v4/regions" >/dev/null; then
		break
	fi
	address=
	sleep 0.1
done
if [[ -z $address ]]; then
	printf 'The fake API did not become ready:\n' >&2
	cat "$tmpdir/adapter.log" >&2
	exit 1
fi

printf 'Running %s against fake API at http://%s\n' "$test_pattern" "$address"
(
	cd -- "$linodego_path/test"
	unset LINODE_FIXTURE_MODE LINODE_CA
	export LINODE_URL="http://$address" LINODE_API_VERSION=v4 LINODE_TOKEN=dummy LINODE_SPEND=0
	go test ./integration -run "$test_pattern" -count=1 -v
) | tee "$tmpdir/test.log"

if ! grep -q '^=== RUN ' "$tmpdir/test.log"; then
	printf 'No tests matched %s\n' "$test_pattern" >&2
	exit 1
fi
