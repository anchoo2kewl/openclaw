// Playwright smoke test for openclaw:
//
//   1. Logs in to the Go dashboard at https://claw.biswas.me/ using the
//      admin credentials from DASHBOARD_URL / ADMIN_* env vars.
//   2. Clicks "Open gateway" (or navigates to /gateway-launch directly).
//   3. Waits for the upstream OpenClaw Control UI to either connect
//      successfully (chat input shows up) or display a terminal error
//      like "pairing required" or "origin not allowed".
//   4. Allow three minutes for manual device approval.
//   5. Writes a screenshot to ./out/<stage>.png and exits non-zero on
//      any hard failure. Each run requires an administrator.
//
// Usage:
//   DASHBOARD_URL=https://claw.biswas.me \
//   ADMIN_USERNAME=admin \
//   ADMIN_PASSWORD=... \
//   node gateway-smoke.mjs

import fs from 'node:fs/promises';
import path from 'node:path';
import { chromium } from 'playwright';

const DASHBOARD_URL = process.env.DASHBOARD_URL || 'https://claw.biswas.me';
const USERNAME      = process.env.ADMIN_USERNAME || 'admin';
const PASSWORD      = process.env.ADMIN_PASSWORD;
if (!PASSWORD) {
  console.error('ADMIN_PASSWORD env var is required');
  process.exit(2);
}

const OUT_DIR = path.join(path.dirname(new URL(import.meta.url).pathname), 'out');
await fs.mkdir(OUT_DIR, { recursive: true });

function log(...args) {
  console.log(new Date().toISOString().slice(11, 19), '·', ...args);
}

async function shot(page, name) {
  const file = path.join(OUT_DIR, `${name}.png`);
  await page.screenshot({ path: file, fullPage: true });
  log('screenshot →', file);
}

const browser = await chromium.launch({ headless: true });
const context = await browser.newContext({
  viewport: { width: 1280, height: 900 },
  ignoreHTTPSErrors: true,
});
const page = await context.newPage();

// Only print the public device ID. The connect message also contains credentials.
function deviceId(payload) {
  let frame;
  try { frame = JSON.parse(payload); } catch { return null; }
  const id = frame?.params?.device?.id;
  return frame?.type === 'req' && frame.method === 'connect' &&
    typeof id === 'string' && /^[a-f0-9]{64}$/.test(id) ? id : null;
}

page.on('websocket', socket => {
  socket.on('framesent', ({ payload }) => {
    const id = deviceId(payload);
    if (id) log('Test browser device ID:', id);
  });
});
page.on('response', r => {
  if (r.status() >= 400) log('[http]', r.status());
});

let hardFail = null;
try {
  // 0. Favicon sanity: /favicon.svg should serve image/svg+xml + 200.
  log('GET /favicon.svg');
  const favResp = await page.request.get(DASHBOARD_URL + '/favicon.svg');
  if (favResp.status() !== 200) {
    console.error(`FAIL: /favicon.svg returned ${favResp.status()}`);
    process.exitCode = 1;
  } else {
    const ct = favResp.headers()['content-type'] || '';
    const body = await favResp.text();
    if (!ct.includes('image/svg')) {
      console.error('FAIL: /favicon.svg content-type is', ct);
      process.exitCode = 1;
    } else if (!body.includes('<svg') || !body.includes('linearGradient')) {
      console.error('FAIL: /favicon.svg body does not look like the brand SVG');
      process.exitCode = 1;
    } else {
      console.log('OK: /favicon.svg', body.length, 'bytes', ct);
    }
  }

  // 1. Login
  log('goto', DASHBOARD_URL + '/login');
  await page.goto(DASHBOARD_URL + '/login', { waitUntil: 'domcontentloaded' });
  await shot(page, '01-login');

  // Sanity: every page must have <link rel="icon" type="image/svg+xml">.
  // Check the login, authed dashboard, and public landing pages.
  const checkFaviconLink = async (label) => {
    const href = await page.getAttribute('link[rel="icon"][type="image/svg+xml"]', 'href').catch(() => null);
    if (!href) {
      console.error(`FAIL: ${label} is missing <link rel=icon type=image/svg+xml>`);
      process.exitCode = 1;
    } else if (!href.includes('favicon.svg')) {
      console.error(`FAIL: ${label} link rel=icon points to ${href}`);
      process.exitCode = 1;
    } else {
      console.log(`OK: ${label} has favicon link`);
    }
    // Brand-mark element should contain inline SVG (not the old ◆ character)
    const markHTML = await page.locator('.brand-mark').first().innerHTML().catch(() => '');
    if (markHTML.includes('<svg')) {
      console.log(`OK: ${label} brand mark renders inline SVG`);
    } else {
      console.error(`FAIL: ${label} brand mark is missing inline SVG (got "${markHTML.slice(0,40)}")`);
      process.exitCode = 1;
    }
  };
  await checkFaviconLink('login page');

  await page.fill('input[name=identifier]', USERNAME);
  await page.fill('input[name=password]', PASSWORD);
  await Promise.all([
    page.waitForURL(u => new URL(u).pathname === '/', { timeout: 10_000 }),
    page.click('button[type=submit]'),
  ]);
  log('login ok, landed on', new URL(page.url()).pathname);
  await shot(page, '02-authed-dashboard');
  await checkFaviconLink('authed dashboard');

  // Verify we see "Log out" on the authed page (cheap sanity).
  await page.waitForSelector('form[action="/logout"]', { timeout: 5_000 });

  // 2. Open gateway in the same tab (target=_blank would spawn a new
  // page — we follow the redirect manually so we can track it).
  // Retry on 502 cold-starts (gateway container can take ~10s after a
  // rebuild before it's ready to accept requests).
  for (let gwAttempt = 1; gwAttempt <= 6; gwAttempt++) {
    log('goto', DASHBOARD_URL + '/gateway-launch', `(attempt ${gwAttempt})`);
    const resp = await page.goto(DASHBOARD_URL + '/gateway-launch', { waitUntil: 'domcontentloaded' });
    // After the /gateway-launch 303, the final response is the gateway
    // HTML at /gateway/... — check its status.
    if (resp && resp.status() === 502) {
      log('gateway 502, sleeping 5s');
      await page.waitForTimeout(5000);
      continue;
    }
    break;
  }
  log('landed on', new URL(page.url()).pathname);
  await shot(page, '03-gateway-first-load');

  // 3. Wait for the Control UI to either show the chat pane or an error.
  // The upstream markup for the connect card is the form with "Connect"
  // button; the "pairing required" state is a small inline error card.
  const deadline = Date.now() + 180_000;
  let finalState = 'unknown';

  for (let attempt = 1; Date.now() < deadline; attempt++) {
    // 3a. Is there a "pairing required" / origin error visible?
    const errText = await page.locator('text=pairing required').first().isVisible();
    const originErr = await page.locator('text=origin not allowed').first().isVisible();
    if (originErr) {
      hardFail = 'origin not allowed — gateway.controlUi.allowedOrigins missing public hostname';
      break;
    }

    if (errText) {
      log(`attempt ${attempt}: pairing required — approve only an exact device ID match`);
      await page.waitForTimeout(3000);
      const connectBtn = page.getByRole('button', { name: /connect/i });
      if (await connectBtn.count() > 0) {
        await connectBtn.first().click({ trial: false });
      }
      await page.waitForTimeout(1500);
      await shot(page, `04-retry-${attempt}`);
      continue;
    }

    // 3b. Has the chat UI actually taken over? Look for a chat input /
    // textarea / send button that only exists post-connection.
    const chatReady =
      (await page.locator('textarea, [role="textbox"]').count()) > 0 &&
      (await page.locator('text=WebSocket URL').count()) === 0;
    if (chatReady) {
      finalState = 'connected';
      break;
    }

    // 3c. Still on the Connect card — click Connect.
    const connectBtn = page.getByRole('button', { name: /connect/i });
    if (await connectBtn.count() > 0) {
      log(`attempt ${attempt}: clicking Connect`);
      await connectBtn.first().click();
      await page.waitForTimeout(2000);
    } else {
      // Neither chat nor connect button — unknown state; wait and retry.
      await page.waitForTimeout(1000);
    }
  }

  await shot(page, '05-final');

  if (hardFail) {
    console.error('HARD FAIL:', hardFail);
    process.exitCode = 1;
  } else if (finalState !== 'connected') {
    console.error('FAIL: gateway chat did not become interactive within 180s');
    process.exitCode = 1;
  } else {
    console.log('OK: gateway chat is interactive');
  }

  // 3b. Try to actually exercise Claude inference through the Chat pane.
  //     Type "Reply with the single word PONG." into the message box and
  //     wait up to 30s for a response bubble. If the gateway can't reach
  //     Claude (wrong auth, 401, etc.) this is where it'll surface.
  if (finalState === 'connected' && !hardFail) {
    try {
      const input = page.locator('textarea, [role="textbox"]').first();
      await input.waitFor({ state: 'visible', timeout: 5000 });
      await input.fill('Reply with just the single word PONG.');
      await input.press('Enter');
      log('sent PONG prompt, waiting for reply…');
      // Watch the chat area for an assistant bubble with "PONG".
      const ok = await page.waitForFunction(() => {
        const text = document.body.innerText || '';
        // Simple heuristic: a PONG token appears somewhere below the
        // prompt we just sent. We check case-insensitively and allow
        // trailing punctuation.
        const matches = text.match(/PONG[.!\s]?/gi) || [];
        return matches.length >= 2; // once in our prompt, once in reply
      }, null, { timeout: 30_000 }).then(() => true).catch(() => false);
      if (ok) {
        console.log('OK: gateway got a real Claude response (PONG)');
      } else {
        console.error('FAIL: gateway Chat pane never echoed PONG — Anthropic credential may not be wired correctly');
        process.exitCode = 1;
      }
      await shot(page, '05b-chat-response');
    } catch (e) {
      log('chat probe errored:', e.message);
      await shot(page, '05b-chat-error');
      process.exitCode = 1;
    }
  }

  // 4. Verify the injected "Back to Dashboard" bar exists on the gateway
  //    HTML and clicking it returns us to "/" (the authed console).
  const backLink = page.locator('#openclaw-backbar a[href="/"]');
  if (await backLink.count() === 0) {
    console.error('FAIL: back-to-dashboard overlay is missing from gateway HTML');
    process.exitCode = 1;
  } else {
    log('clicking back-to-dashboard');
    await Promise.all([
      page.waitForURL(u => new URL(u).pathname === '/', { timeout: 8_000 }),
      backLink.first().click(),
    ]);
    await shot(page, '06-back-to-dashboard');
    // Sanity: the new nav bar should say "openclaw" and show "Log out".
    if (await page.locator('nav.nav .brand').count() === 0) {
      console.error('FAIL: authed dashboard nav did not render');
      process.exitCode = 1;
    } else if (await page.locator('form[action="/logout"]').count() === 0) {
      console.error('FAIL: logout form missing from authed dashboard');
      process.exitCode = 1;
    } else {
      console.log('OK: back-to-dashboard works and authed nav rendered');
    }
  }

  // 5. Token leak guard — make sure no page we rendered contains a
  //    Claude Code subscription token (prefix sk-ant-oat01) or a
  //    classic Anthropic API key (prefix sk-ant-api03).
  const currentContent = await page.content();
  if (/sk-ant-oat[0-9]{2}-/i.test(currentContent) || /sk-ant-api[0-9]{2}-/i.test(currentContent)) {
    console.error('HARD FAIL: Anthropic-shaped token leaked into page HTML');
    process.exitCode = 1;
  } else {
    console.log('OK: no anthropic token in authed dashboard HTML');
  }

  // 6. Sanity-check the public landing page (hit / with no cookie).
  await context.clearCookies();
  await page.goto(DASHBOARD_URL + '/', { waitUntil: 'domcontentloaded' });
  await shot(page, '07-public-landing');
  await checkFaviconLink('public landing');
  // The gateway back-bar SVG should also be there when we re-visit /gateway/
  // … but we already navigated away. Hit the gateway path one more time.
  const heroCount = await page.locator('.landing-hero h1').count();
  if (heroCount === 0) {
    console.error('FAIL: public landing hero did not render');
    process.exitCode = 1;
  } else {
    console.log('OK: public landing rendered');
  }
  const publicContent = await page.content();
  if (/sk-ant-oat[0-9]{2}-/i.test(publicContent) || /sk-ant-api[0-9]{2}-/i.test(publicContent)) {
    console.error('HARD FAIL: Anthropic-shaped token leaked into public landing HTML');
    process.exitCode = 1;
  } else {
    console.log('OK: no anthropic token in public landing HTML');
  }
} catch (err) {
  console.error('UNEXPECTED:', err);
  await shot(page, 'crash');
  process.exitCode = 1;
} finally {
  await context.close();
  await browser.close();
}
