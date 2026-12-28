#!/usr/bin/env bash
# Checks a running GoPay server from the outside: health, registration, login
# and an authenticated request. It leaves behind one test user.
#
#   scripts/smoke.sh http://localhost:8080
set -euo pipefail

url=${1:?usage: scripts/smoke.sh URL}
email="smoke-$(date +%s)-$RANDOM@example.com"
password=$(openssl rand -hex 16)

# call WANTED_STATUS CURL_ARGS... prints the body, or fails.
call() {
  local want=$1 out status
  shift
  out=$(curl -sS --max-time 15 -w '\n%{http_code}' "$@")
  status=${out##*$'\n'}
  if [ "$status" != "$want" ]; then
    echo "got $status, want $want: ${*: -1}" >&2
    return 1
  fi
  echo "${out%$'\n'*}"
}

call 200 "$url/health" >/dev/null
call 200 "$url/ready" >/dev/null
call 401 "$url/api/v1/wallet/balance" >/dev/null

call 201 -d "{\"email\":\"$email\",\"full_name\":\"Smoke Test\",\"password\":\"$password\"}" \
  "$url/api/v1/auth/register" >/dev/null
login=$(call 200 -d "{\"email\":\"$email\",\"password\":\"$password\"}" "$url/api/v1/auth/login")
token=$(sed -E 's/.*"access_token":"([^"]+)".*/\1/' <<<"$login")

balance=$(call 200 -H "Authorization: Bearer $token" "$url/api/v1/wallet/balance")
if [[ $balance != *'"amount":0,'* ]]; then
  echo "unexpected balance: $balance" >&2
  exit 1
fi
echo "smoke test passed"
