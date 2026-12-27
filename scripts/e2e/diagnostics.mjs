// Only print the public device ID. The connect message also contains credentials.
export function deviceId(payload) {
  let frame;
  try { frame = JSON.parse(payload); } catch { return null; }
  const id = frame?.params?.device?.id;
  return frame?.type === 'req' && frame.method === 'connect' &&
    typeof id === 'string' && /^[a-f0-9]{64}$/.test(id) ? id : null;
}

// Resource URLs, browser messages and exception text can contain credentials.
export function watchErrors(page, log) {
  page.on('pageerror', error => {
    const kind = ['TypeError', 'SyntaxError', 'ReferenceError', 'RangeError'].includes(error.name)
      ? error.name : 'Error';
    log('[pageerror]', kind);
  });
  page.on('console', message => {
    if (message.type() === 'error') log('[console] error');
  });
  page.on('response', response => {
    if (response.status() >= 400) log('[http]', response.status(), response.request().resourceType());
  });
}
