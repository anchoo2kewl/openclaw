#!/usr/bin/env bash
# Run the config merge without a network service or persistent credentials.
set -euo pipefail
cd "$(dirname "$0")"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export OPENCLAW_STATE_DIR=$tmp PATH="$tmp:$PATH"
unset OPENCLAW_GATEWAY_TOKEN OPENCLAW_PUBLIC_ORIGINS
printf '%s\n' '#!/bin/sh' 'test "$1" = gateway && touch "$OPENCLAW_STATE_DIR/started"' > "$tmp/openclaw"
chmod +x "$tmp/openclaw"
if ./entrypoint.sh 2>/dev/null; then exit 1; fi
test ! -e "$tmp/started"
export OPENCLAW_GATEWAY_TOKEN
OPENCLAW_GATEWAY_TOKEN=$(openssl rand -hex 32)
./entrypoint.sh >/dev/null
test -f "$tmp/started"
node -e '
const fs = require("node:fs");
const assert = require("node:assert/strict");
const path = process.argv[1];
const cfg = JSON.parse(fs.readFileSync(path));
assert.equal(fs.statSync(path).mode & 0o777, 0o600);
assert.equal(cfg.gateway.auth.mode, "token");
assert.equal(cfg.gateway.bind, "lan");
' "$tmp/openclaw.json"
rm "$tmp/started"
printf 'invalid' > "$tmp/openclaw.json"
if ./entrypoint.sh 2>/dev/null; then exit 1; fi
test "$(cat "$tmp/openclaw.json")" = invalid
test ! -e "$tmp/started"
for invalid in '[]' 'null' '{"gateway":[]}' '{"gateway":null}' '{"gateway":{"controlUi":[]}}' '{"channels":[]}' '{"agents":[]}' '{"agents":{"defaults":[]}}' '{"agents":{"defaults":{"model":[]}}}' '{"gateway":{"controlUi":{"allowedOrigins":"invalid"}}}' '{"gateway":{"controlUi":{"allowedOrigins":[2]}}}'; do
  printf '%s' "$invalid" > "$tmp/openclaw.json"
  if ./entrypoint.sh 2>/dev/null; then exit 1; fi
  test "$(cat "$tmp/openclaw.json")" = "$invalid"
  test ! -e "$tmp/started"
done
printf '{"other":1,"agents":{"defaults":{"model":"provider/model"}}}' > "$tmp/openclaw.json"
./entrypoint.sh >/dev/null
test -f "$tmp/started"
node -e '
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = process.argv[1];
const config = JSON.parse(fs.readFileSync(path));
assert.equal(fs.statSync(path).mode & 0o777, 0o600);
assert.equal(config.other, 1);
assert.equal(config.agents.defaults.model.primary, "provider/model");
assert.equal(config.gateway.auth.mode, "token");
assert(config.gateway.auth.token === process.env.OPENCLAW_GATEWAY_TOKEN);
assert.equal(config.gateway.bind, "lan");
' "$tmp/openclaw.json"
