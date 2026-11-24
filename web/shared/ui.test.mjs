import test from 'node:test';
import assert from 'node:assert/strict';
import { cap, client, fieldError, lines, minutes, num, route, sentence, size, snippet } from './ui.js';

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

test('minutes estimates listening time at 160 words per minute', () => {
  assert.equal(minutes(160), 1);
  assert.equal(minutes(239), 1);
  assert.equal(minutes(241), 2);
  assert.equal(minutes(320, 2), 1);
  assert.equal(minutes(480, 1.5), 2);
  assert.equal(minutes(80, 4), 1);
  assert.equal(minutes(0), 1);
});

test('fieldError tags the same error object with the field name', () => {
  const err = new Error('already in use');
  assert.equal(fieldError(err, 'slug'), err);
  assert.equal(err.field, 'slug');
});

test('sentence capitalises a plain lowercase first word only', () => {
  assert.equal(sentence('the page answered 404'), 'The page answered 404');
  assert.equal(sentence('wrong password'), 'Wrong password');
  assert.equal(sentence('feed_image_url must be an https address'), 'feed_image_url must be an https address');
  assert.equal(sentence('blog.example.com is not a verified domain'), 'blog.example.com is not a verified domain');
  assert.equal(sentence('"kokoro" is not one of the engines'), '"kokoro" is not one of the engines');
  assert.equal(sentence('Already saved'), 'Already saved');
  assert.equal(sentence(''), '');
});

test('every dashboard module links', async () => {
  const site = await import('./site.js'); // pulls in ui.js, motion.js, settings.js and the seven views
  assert.deepEqual(site.TABS.map(([id]) => id), ['install', 'voice', 'content', 'feed', 'activity', 'danger', 'docs']);
  assert.equal(typeof site.siteView, 'function');
  assert.equal(typeof site.secretPanel, 'function');
});
