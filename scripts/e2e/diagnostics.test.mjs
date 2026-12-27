import assert from 'node:assert/strict';
import { EventEmitter } from 'node:events';
import test from 'node:test';
import { deviceId, watchErrors } from './diagnostics.mjs';

test('only a connect request with a public device ID identifies a browser', () => {
  const id = 'a'.repeat(64);
  const frame = { type: 'req', method: 'connect', params: { device: { id } } };
  assert.equal(deviceId(JSON.stringify(frame)), id);
  for (const value of ['invalid', 'null', '{}', JSON.stringify({ ...frame, method: 'other' }),
    JSON.stringify({ ...frame, type: 'res' })]) {
    assert.equal(deviceId(value), null);
  }
  frame.params.device.id = 'invalid';
  assert.equal(deviceId(JSON.stringify(frame)), null);
});

test('record browser failures without URLs or message contents', () => {
  const page = new EventEmitter();
  const events = [];
  watchErrors(page, (...args) => events.push(args));
  page.emit('console', { type: () => 'error', text: () => 'private' });
  page.emit('pageerror', new TypeError('private'));
  page.emit('pageerror', { name: 'private' });
  for (const code of [200, 404]) {
    page.emit('response', { status: () => code, url: () => 'private',
      request: () => ({ resourceType: () => 'script' }) });
  }
  assert.deepEqual(events, [['[console] error'], ['[pageerror]', 'TypeError'],
    ['[pageerror]', 'Error'], ['[http]', 404, 'script']]);
});
