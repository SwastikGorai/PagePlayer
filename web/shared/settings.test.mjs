import test from 'node:test';
import assert from 'node:assert/strict';
import { ACTIONS, SETTINGS, allDocs, anchor, setting } from './settings.js';

const TABS = ['install', 'voice', 'content', 'feed', 'activity', 'danger', 'docs'];

test('the registry covers exactly the site settings', () => {
  assert.deepEqual(Object.keys(SETTINGS).sort(), [
    'content_selector', 'domains', 'engine', 'exclude_selectors', 'feed_author', 'feed_block', 'feed_category',
    'feed_copyright', 'feed_description', 'feed_explicit', 'feed_image_url', 'feed_language', 'feed_new_url',
    'feed_owner_email', 'feed_owner_name', 'feed_title', 'max_new_posts_per_day', 'name', 'quota_chars_per_day',
    'sitemap_url', 'slug', 'speed', 'status', 'voice',
  ]);
});

test('every setting has a tab, a label and prose', () => {
  for (const [name, s] of Object.entries(SETTINGS)) {
    assert.ok(TABS.includes(s.tab), `${name} needs a tab`);
    assert.ok(s.label, `${name} needs a label`);
    assert.ok(s.what && s.how, `${name} needs what and how`);
  }
});

test('every action has a tab, an anchor and prose', () => {
  assert.deepEqual(Object.keys(ACTIONS).sort(), ['badge', 'delete-site', 'feed-address', 'prewarm', 'publish-hook', 'rotate-keys', 'verify-domain']);
  for (const [name, a] of Object.entries(ACTIONS)) {
    assert.ok(TABS.includes(a.tab), `${name} needs a tab`);
    assert.ok(a.label, `${name} needs a label`);
    assert.match(a.anchor, /^a-/, `${name} needs an anchor`);
    assert.ok(a.what && a.how, `${name} needs what and how`);
  }
});

test('anchor names a field, an action, or nothing', () => {
  assert.equal(anchor('speed'), 'f-speed');
  assert.equal(anchor('badge'), 'a-badge');
  assert.equal(anchor('nope'), null);
});

test('every controllable setting carries its control id; only name and slug are create-time', () => {
  assert.deepEqual(Object.keys(SETTINGS).filter((n) => SETTINGS[n].atCreate).sort(), ['name', 'slug']);
  for (const [name, s] of Object.entries(SETTINGS)) {
    if (s.atCreate || s.operator) continue;
    assert.equal(anchor(name), `f-${name}`, `${name} needs a form control documented`);
  }
});

test('setting returns field props only and never documentation', () => {
  const speed = setting('speed', { type: 'number', value: 1, step: 0.05 });
  assert.deepEqual(Object.keys(speed).sort(), ['hint', 'label', 'max', 'min', 'name', 'step', 'type', 'value']);
  assert.equal(speed.min, 0.25);
  assert.equal(speed.max, 4);
  for (const key of ['tab', 'what', 'how', 'example', 'limit', 'operator']) assert.ok(!(key in speed), `${key} leaks into fields`);
  const domains = setting('domains', { type: 'lines', value: ['a.example.com'] });
  assert.equal(domains.max, 10);
  assert.equal(domains.validate(['a.example.com']), '');
  assert.match(domains.validate(['https://a.example.com']), /bare hostnames/i);
  assert.throws(() => setting('nope'), /unknown setting/);
});

test('allDocs merges settings and actions in a stable order', () => {
  const docs = allDocs();
  assert.equal(docs.length, Object.keys(SETTINGS).length + Object.keys(ACTIONS).length);
  assert.equal(docs[0].name, 'name');
  assert.equal(docs[docs.length - 1].name, 'delete-site');
  assert.deepEqual(docs.filter((d) => d.operator).map((d) => d.name), ['status', 'quota_chars_per_day', 'max_new_posts_per_day']);
  for (const d of docs) {
    assert.ok(TABS.includes(d.tab), `${d.name} needs a tab`);
    assert.ok(d.label && d.anchor, `${d.name} needs a label and an anchor`);
    assert.ok(d.what && d.how, `${d.name} needs what and how`);
  }
});
