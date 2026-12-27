#!/usr/bin/env bash
# openclaw gateway entrypoint.
#
# On every start we merge our enforced settings into the persisted
# openclaw.json so that:
#   - gateway.mode is set to "local" (required, or the CLI refuses to boot)
#   - gateway.bind is set to "lan" so sibling containers can reach us
#   - gateway.port matches OPENCLAW_GATEWAY_PORT
#   - gateway.auth.token matches OPENCLAW_GATEWAY_TOKEN (shared with the
#     bot container's reverse proxy via docker-compose env_file)
#
# We do the merge with node so we keep whatever else openclaw has written
# to the config over time (sessions, channel state, etc.).
set -euo pipefail
: "${OPENCLAW_GATEWAY_TOKEN:?Gateway token required}"
umask 077

STATE_DIR="${OPENCLAW_STATE_DIR:-/home/gateway/.openclaw}"
CONFIG_FILE="${STATE_DIR}/openclaw.json"
mkdir -p "${STATE_DIR}"

node -e '
const fs = require("fs");
const path = process.argv[1];
let cfg = {};
try { cfg = JSON.parse(fs.readFileSync(path, "utf8")); } catch (err) { if (err.code !== "ENOENT") throw err; }
function requireObject(value) {
  if (!value || typeof value !== "object" || Array.isArray(value)) {
    throw new Error("Expected a configuration object");
  }
  return value;
}
requireObject(cfg);
cfg.gateway = requireObject(cfg.gateway === undefined ? {} : cfg.gateway);
cfg.gateway.mode = "local";
cfg.gateway.bind = "lan";
cfg.gateway.port = parseInt(process.env.OPENCLAW_GATEWAY_PORT || "18789", 10);
cfg.gateway.auth = { mode: "token", token: process.env.OPENCLAW_GATEWAY_TOKEN };
// Public origin(s) that are allowed to connect to the gateway WebSocket.
// We serve the Control UI behind our own reverse proxy, so the browser
// Origin header is whatever the user hits from the outside — we inject
// all configured origins into the allow-list on every restart.
const publicOrigins = (process.env.OPENCLAW_PUBLIC_ORIGINS || "")
  .split(",")
  .map(s => s.trim())
  .filter(Boolean);
cfg.gateway.controlUi = requireObject(cfg.gateway.controlUi === undefined ? {} : cfg.gateway.controlUi);
const { allowedOrigins = [] } = cfg.gateway.controlUi;
if (!Array.isArray(allowedOrigins) || !allowedOrigins.every(origin => typeof origin === "string")) {
  throw new Error("Expected an array of origins");
}
const existing = new Set(allowedOrigins);
existing.add("http://localhost:18789");
existing.add("http://127.0.0.1:18789");
for (const o of publicOrigins) existing.add(o);
cfg.gateway.controlUi.allowedOrigins = Array.from(existing);
// The Go bot container owns the Telegram long-poll for @clawdy. Make
// absolutely sure the upstream gateway never tries to become a second
// consumer — two processes racing getUpdates drops messages.
cfg.channels = requireObject(cfg.channels === undefined ? {} : cfg.channels);
cfg.channels.telegram = { enabled: false };

// Default agent model: pick a Claude Sonnet via the Anthropic direct
// provider. The ANTHROPIC_API_KEY env var (set via gateway.env from the
// bot container'\''s CLAUDE_CODE_OAUTH_TOKEN) supplies the credential.
// We never persist the key into this JSON file — only the chosen model
// identifier — so keep the file private because it contains the gateway token.
cfg.agents = requireObject(cfg.agents === undefined ? {} : cfg.agents);
cfg.agents.defaults = requireObject(cfg.agents.defaults === undefined ? {} : cfg.agents.defaults);
const { model = {} } = cfg.agents.defaults;
cfg.agents.defaults.model = typeof model === "string" ? { primary: model } : requireObject(model);
if (!cfg.agents.defaults.model.primary) {
  cfg.agents.defaults.model.primary = "anthropic/claude-sonnet-4-5";
}

const tmp = path + "." + crypto.randomUUID();
try {
  fs.writeFileSync(tmp, JSON.stringify(cfg, null, 2) + "\n", { mode: 0o600, flag: "wx" });
  fs.renameSync(tmp, path);
} catch (err) {
  if (err.code !== "EEXIST") fs.rmSync(tmp, { force: true });
  throw err;
}
console.log("gateway: config merged into " + path);
console.log("gateway: allowed origins: " + cfg.gateway.controlUi.allowedOrigins.join(", "));
console.log("gateway: default model: " + cfg.agents.defaults.model.primary);
console.log("gateway: anthropic credential: " + (process.env.ANTHROPIC_API_KEY ? "present" : "missing"));
' "${CONFIG_FILE}"

# An administrator must approve each new device.
echo "gateway: starting on :${OPENCLAW_GATEWAY_PORT:-18789}"
exec openclaw gateway --port "${OPENCLAW_GATEWAY_PORT:-18789}" --allow-unconfigured
