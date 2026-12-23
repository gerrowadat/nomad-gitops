#!/bin/sh
# Fail if govulncheck found a vulnerability that nomad-gitops both reaches and
# can fix by upgrading.
#
# Usage: govulncheck-gate.sh <file>   (output of `govulncheck -format json`)
#
# govulncheck exits 0 in its json and sarif formats whatever it finds, so CI
# needs this to notice. Two kinds of finding are reported by govulncheck but do
# not fail the gate: vulnerable code that is never called, and advisories with
# no fixed version, which nobody can act on yet.
set -eu

file=$1

# govulncheck writes a config message first. Without one the scan did not run,
# and "no findings" would be a false pass.
if ! jq -se 'any(.[]; .config != null)' "$file" >/dev/null; then
	echo "govulncheck gate: $file is not govulncheck JSON output" >&2
	exit 2
fi

# A finding is a call into vulnerable code when its first frame names a function.
found=$(jq -rs '
	[.[] | .finding // empty
	 | select(.trace[0].function != null and (.fixed_version // "") != "")
	 | "\(.osv): \(.trace[0].module), fixed in \(.fixed_version)"]
	| unique[]' "$file")

if [ -n "$found" ]; then
	echo "Reachable vulnerabilities with a fix available:"
	echo "$found"
	echo "Run 'govulncheck ./...' locally for the call traces."
	exit 1
fi
echo "No reachable vulnerabilities with a fix available."
