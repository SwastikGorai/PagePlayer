import test from 'node:test';
import assert from 'node:assert/strict';
import { api, snippet } from './app.js';

const reply = (status, body) => async () => ({
  ok: status < 400, status, statusText: 'status text', json: async () => body,
});

test('api returns the parsed body and sends JSON with the session cookie', async () => {
  let seen;
  const out = await api('POST', '/v1/me/sites', { slug: 'a' }, async (path, options) => {
    seen = { path, options };
    return reply(201, { id: '1' })();
  });
  assert.deepEqual(out, { id: '1' });
  assert.equal(seen.options.credentials, 'same-origin');
  assert.equal(seen.options.headers['Content-Type'], 'application/json');
  assert.equal(seen.options.body, '{"slug":"a"}');
});

test('api throws the server message with the status', async () => {
  await assert.rejects(api('GET', '/v1/me', null, reply(401, { error: 'sign in first' })),
    (err) => err.status === 401 && err.message === 'sign in first');
});

test('snippet carries the site key', () => {
  assert.equal(snippet('https://audio.example.com', 'pk_abc'),
    '<script async src="https://audio.example.com/badge.js" data-site-key="pk_abc"></script>');
});
