#!/usr/bin/env bash
# Tests the exact python3 JSON-parsing snippets used by
# scripts/dev.sh to seed the AWS Emulator Cognito pool
# (list/create pool, list/create client, initiate-auth token).
#
# The snippets below are copied verbatim from scripts/dev.sh —
# keep them in sync when dev.sh changes. This guards the fix for
# the ineffective pool-ID fallback identified in review (a broken
# first pipeline feeding a `|| true=$(...)` assignment, which
# could return garbage/empty pooled IDs). The current logic is a
# single pipeline per lookup: parse stdout JSON, print the id or
# an empty string; empty triggers the create call in dev.sh.
#
# No AWS, no network, no credentials: canned JSON only.
set -u

PASS=0; FAIL=0
run_snippet() { # $1 = JSON input, $2 = python snippet (verbatim from dev.sh)
  printf '%s' "$1" | python3 -c "$2" 2>/dev/null
}
assert_eq() { # $1 = description, $2 = expected, $3 = actual
  if [ "$2" = "$3" ]; then
    PASS=$((PASS+1)); printf 'PASS: %s\n' "$1"
  else
    FAIL=$((FAIL+1)); printf 'FAIL: %s — expected [%s], got [%s]\n' "$1" "$2" "$3" >&2
  fi
}

POOL_LOOKUP='import sys,json; d=json.load(sys.stdin); m=[p['\''Id'\''] for p in d.get('\''UserPools'\'',[]) if p.get('\''Name'\'')=='\''kubeservice-local'\'']; print(m[0] if m else '\'''\'')'
POOL_CREATE='import sys,json; print(json.load(sys.stdin).get('\''UserPool'\'',{}).get('\''Id'\'','\'''\''))'
CLIENT_LOOKUP='import sys,json; d=json.load(sys.stdin); c=d.get('\''UserPoolClients'\'',[]); print(c[0]['\''ClientId'\''] if c else '\'''\'')'
CLIENT_CREATE='import sys,json; print(json.load(sys.stdin).get('\''UserPoolClient'\'',{}).get('\''ClientId'\'','\'''\''))'
TOKEN_GET='import sys,json; print(json.load(sys.stdin).get('\''AuthenticationResult'\'',{}).get('\''AccessToken'\'','\'''\''))'

# --- pool lookup / create fallback behaviour ---------------------------------
assert_eq 'pool lookup finds seeded pool among others' 'us-east-1_AbC123' \
  "$(run_snippet '{"UserPools":[{"Id":"us-east-1_Xyz","Name":"other"},{"Id":"us-east-1_AbC123","Name":"kubeservice-local"}]}' "$POOL_LOOKUP")"
assert_eq 'pool lookup empty when no matching pool (dev.sh then creates)' '' \
  "$(run_snippet '{"UserPools":[{"Id":"us-east-1_Xyz","Name":"other"}]}' "$POOL_LOOKUP")"
assert_eq 'pool lookup empty on empty response object' '' \
  "$(run_snippet '{}' "$POOL_LOOKUP")"
assert_eq 'pool lookup empty on error-shaped JSON' '' \
  "$(run_snippet '{"message":"boom"}' "$POOL_LOOKUP")"
assert_eq 'pool lookup empty on invalid JSON (aws failure)' '' \
  "$(run_snippet 'not json' "$POOL_LOOKUP")"
assert_eq 'pool create response parses Id' 'us-east-1_New1' \
  "$(run_snippet '{"UserPool":{"Id":"us-east-1_New1","Name":"kubeservice-local"}}' "$POOL_CREATE")"
assert_eq 'pool create empty on error-shaped JSON' '' \
  "$(run_snippet '{"message":"boom"}' "$POOL_CREATE")"

# --- client lookup / create ----------------------------------------------------
assert_eq 'client lookup returns first client' 'client-abc' \
  "$(run_snippet '{"UserPoolClients":[{"ClientId":"client-abc","ClientName":"kubeservice-local-api"}]}' "$CLIENT_LOOKUP")"
assert_eq 'client lookup empty when none (dev.sh then creates)' '' \
  "$(run_snippet '{"UserPoolClients":[]}' "$CLIENT_LOOKUP")"
assert_eq 'client create response parses ClientId' 'client-new' \
  "$(run_snippet '{"UserPoolClient":{"ClientId":"client-new"}}' "$CLIENT_CREATE")"

# --- initiate-auth token extraction --------------------------------------------
assert_eq 'token extracted from AuthenticationResult' 'tok123' \
  "$(run_snippet '{"AuthenticationResult":{"AccessToken":"tok123","IdToken":"id456"}}' "$TOKEN_GET")"
assert_eq 'token empty on challenge response (no AuthenticationResult)' '' \
  "$(run_snippet '{"ChallengeName":"FORCE_CHANGE_PASSWORD"}' "$TOKEN_GET")"
assert_eq 'token empty on invalid JSON' '' \
  "$(run_snippet 'not json' "$TOKEN_GET")"

echo "cognito parsing: $PASS passed, $FAIL failed"
[ "$FAIL" -eq 0 ] || exit 1
exit 0
