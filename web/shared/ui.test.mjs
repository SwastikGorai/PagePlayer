import test from 'node:test';
import assert from 'node:assert/strict';
import { cap, client, lines, num, route, size, snippet } from './ui.js';

const reply = (status, body) => async () => ({ ok: status < 400, status, statusText: 'status text', json: async () => body });

test('client sends JSON with the session cookie and returns the parsed body', async () => {
  let seen;
  const api = client({ fetchFn: async (path, options) => { seen = { path, options }; return reply(201, { id: '1' })(); } });
  assert.deepEqual(await api('POST', '/v1/me/sites', { slug: 'a' }), { id: '1' });
  assert.equal(seen.options.credentials, 'same-origin');
  assert.equal(seen.options.headers['Content-Type'], 'application/json');
  assert.equal(seen.options.headers.Authorization, undefined);
  assert.equal(seen.options.body, '{"slug":"a"}');
});

test('client sends the operator token as a Bearer header', async () => {
  let seen;
  const api = client({ token: () => 'secret', fetchFn: async (path, options) => { seen = options; return reply(200, [])(); } });
  await api('GET', '/admin/plans');
  assert.equal(seen.headers.Authorization, 'Bearer secret');
  assert.equal(seen.body, undefined);
});

test('client throws the server message and reports a 401', async () => {
  let signedOut = 0;
  const api = client({ onUnauthorized: () => { signedOut++; }, fetchFn: reply(401, { error: 'sign in first' }) });
  await assert.rejects(api('GET', '/v1/me'), (err) => err.status === 401 && err.message === 'sign in first');
  assert.equal(signedOut, 1);
  const other = client({ onUnauthorized: () => { signedOut++; }, fetchFn: reply(409, { error: 'your plan allows 1 sites' }) });
  await assert.rejects(other('POST', '/v1/me/sites', {}), (err) => err.status === 409);
  assert.equal(signedOut, 1);
});

test('route splits the hash into decoded parts', () => {
  assert.deepEqual(route('#/sites/abc/voice'), ['sites', 'abc', 'voice']);
  assert.deepEqual(route('#/accounts/all/a%40b.com'), ['accounts', 'all', 'a@b.com']);
  assert.deepEqual(route(''), []);
  assert.deepEqual(route('#/'), []);
});

test('a limit of zero reads as unlimited', () => {
  assert.equal(cap(0), 'unlimited');
  assert.equal(cap(200000), '200,000');
  assert.equal(num(1234567), '1,234,567');
  assert.deepEqual([0, 900, 1536, 5 * 1024 ** 3].map(size), ['0 B', '900 B', '1.5 KB', '5.0 GB']);
});

test('lines accepts newlines and commas and drops blanks', () => {
  assert.deepEqual(lines(' a.example.com \n\nb.example.com, c.example.com '), ['a.example.com', 'b.example.com', 'c.example.com']);
  assert.deepEqual(lines(''), []);
});

test('snippet carries the site key', () => {
  assert.equal(snippet('https://audio.example.com', 'pk_abc'),
    '<script async src="https://audio.example.com/badge.js" data-site-key="pk_abc"></script>');
});
