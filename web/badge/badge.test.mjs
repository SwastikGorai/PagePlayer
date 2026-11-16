import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import vm from 'node:vm';

const source = readFileSync(new URL('./badge.js', import.meta.url), 'utf8');

function element(tag) {
  const listeners = {};
  return {
    tag, children: [], style: { setProperty(k, val) { this[k] = val; } }, attrs: {}, textContent: '',
    setAttribute(k, v) { this.attrs[k] = v; },
    getAttribute(k) { return k in this.attrs ? this.attrs[k] : null; },
    appendChild(c) { this.children.push(c); },
    insertBefore(c) { this.children.unshift(c); },
    addEventListener(name, fn) { (listeners[name] ||= []).push(fn); },
    removeEventListener(name, fn) { listeners[name] = (listeners[name] || []).filter((f) => f !== fn); },
    fire(name, ev) { (listeners[name] || []).slice().forEach((fn) => fn(ev)); },
  };
}

function harness(replies, found = { status: 'none' }) {
  const calls = [];
  const lookups = [];
  const timers = [];
  const players = [];
  const body = element('body');
  const script = element('script');
  script.attrs['data-site-key'] = 'pk_test';
  script.src = 'https://audio.example/badge.js';
  script.parentNode = body;
  const sandbox = {
    URL: Object.assign(function (u) { return new URL(u); }, { createObjectURL: () => 'blob:silence' }),
    Blob: function () {},
    Uint8Array, DataView, Math, JSON, Promise, Error, encodeURIComponent,
    location: { href: 'https://blog.example/post#top' },
    document: {
      currentScript: script, body, head: element('head'),
      createElement: element,
      querySelector: (sel) => (sel === 'link[rel="canonical"]' ? { href: 'https://blog.example/canonical' } : null),
      addEventListener() {},
    },
    Audio: function () {
      const p = element('audio');
      p.readyState = 4;
      p.plays = 0;
      p.play = () => { p.plays += 1; p.paused = false; return Promise.resolve(); };
      p.pause = () => { p.paused = true; };
      players.push(p);
      return p;
    },
    fetch: (url, init) => {
      const peek = url.includes('/v1/lookup?');
      (peek ? lookups : calls).push({ url, init });
      const reply = peek ? found : replies.shift();
      return Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(reply) });
    },
    setTimeout: (fn) => { timers.push(fn); return timers.length; },
    clearTimeout() {},
  };
  vm.runInNewContext(source, sandbox);
  const root = body.children[0];
  const [button, text, , voice] = root.children;
  const [status, meta] = text.children;
  const settle = () => new Promise((resolve) => setImmediate(resolve));
  return { calls, lookups, wave: root.children[2], timers, players, root, button, status, meta, voice, settle, tick: async () => { timers.shift()(); await settle(); } };
}

const seg = (i) => ({ index: i, url: `https://audio.example/audio/seg/${i}.mp3`, duration_ms: 1000 });

test('mounts an accessible idle button and only looks the article up', async () => {
  const h = harness([], { status: 'ready', duration_ms: 125000, engine: 'kokoro', voice: 'af_heart' });
  assert.equal(h.root.attrs['data-state'], 'idle');
  assert.equal(h.status.textContent, 'Listen');
  assert.equal(h.button.attrs['aria-label'], 'Listen to this article');
  assert.equal(h.status.attrs.role, 'status');
  assert.equal(h.meta.textContent, '');
  assert.equal(h.status.attrs['aria-live'], 'polite');
  assert.equal(h.root.style['--pp-surface'], '#FBF8F2');
  assert.equal(h.calls.length, 0);
  assert.equal(h.lookups.length, 1);
  assert.equal(h.lookups[0].url, 'https://audio.example/v1/lookup?site_key=pk_test&url=https%3A%2F%2Fblog.example%2Fcanonical');
  await h.settle();
  assert.equal(h.meta.textContent, '· 2 min');
  assert.equal(h.voice.textContent, 'Kokoro · af_heart');
  assert.equal(h.calls.length, 0);
});

test('the waveform shows what is made and what is played', async () => {
  const h = harness([
    { status: 'preparing', job_id: 'j1', mode: 'progressive', gap_ms: 0, chunks: 4 },
    { status: 'preparing', job_id: 'j1', mode: 'progressive', gap_ms: 0, chunks: 4, segments: [seg(0), seg(1)] },
  ]);
  const colors = () => h.wave.children.map((b) => b.style.background);
  assert.ok(colors().every((c) => c === 'var(--pp-ink3)'));
  h.button.fire('click');
  await h.settle();
  assert.ok(colors().every((c) => c === 'var(--pp-pending)'));
  await h.tick();
  assert.equal(h.root.attrs['data-state'], 'playing');
  h.players[0].currentTime = 1.5;
  h.players[0].fire('timeupdate');
  const c = colors();
  assert.equal(c[0], 'var(--pp-ink)');
  assert.match(c[9], /pageplayer-accent/);
  assert.equal(c[11], 'var(--pp-ink3)');
  assert.equal(c[12], 'var(--pp-pending)');
});

test('plays segments in order, then switches to the finished file at the right offset', async () => {
  const h = harness([
    { status: 'preparing', job_id: 'j1', mode: 'progressive', gap_ms: 240 },
    { status: 'preparing', job_id: 'j1', mode: 'progressive', gap_ms: 240, segments: [seg(0), seg(1)] },
    { status: 'preparing', job_id: 'j1', mode: 'progressive', gap_ms: 240, segments: [seg(0), seg(1), seg(3)] },
    { status: 'ready', audio_url: 'https://audio.example/audio/rev/final.mp3' },
  ]);
  h.button.fire('click');
  await h.settle();
  assert.equal(h.calls[0].url, 'https://audio.example/v1/resolve');
  assert.deepEqual(JSON.parse(h.calls[0].init.body), { site_key: 'pk_test', url: 'https://blog.example/canonical', v: '1' });
  assert.equal(h.root.attrs['data-state'], 'preparing');

  await h.tick();
  assert.equal(h.calls[1].url, 'https://audio.example/v1/jobs/j1');
  assert.equal(h.root.attrs['data-state'], 'playing');
  assert.equal(h.players[0].src, seg(0).url);
  assert.equal(h.players[1].src, seg(1).url);

  h.players[0].fire('ended');
  await h.settle();
  assert.equal(h.root.attrs['data-state'], 'playing');
  assert.equal(h.players[1].plays, 2);

  h.players[1].fire('ended');
  assert.equal(h.root.attrs['data-state'], 'buffering');
  await h.tick();
  assert.equal(h.root.attrs['data-state'], 'buffering', 'segment 3 without segment 2 is not playable');

  await h.tick();
  assert.equal(h.players[0].src, 'https://audio.example/audio/rev/final.mp3');
  assert.equal(h.players[0].currentTime, 2.48);
  assert.equal(h.root.attrs['data-state'], 'playing');

  h.button.fire('click');
  assert.equal(h.root.attrs['data-state'], 'paused');
  assert.equal(h.players[0].paused, true);
  h.button.fire('click');
  await h.settle();
  assert.equal(h.root.attrs['data-state'], 'playing');

  h.players[0].fire('ended');
  assert.equal(h.root.attrs['data-state'], 'idle');
});

test('a ready article plays the finished file at once', async () => {
  const h = harness([{ status: 'ready', audio_url: 'https://audio.example/audio/rev/a.mp3' }]);
  h.button.fire('click');
  await h.settle();
  assert.equal(h.players[0].src, 'https://audio.example/audio/rev/a.mp3');
  assert.equal(h.root.attrs['data-state'], 'playing');
  assert.equal(h.timers.length, 0);
});

test('background mode waits for the finished file', async () => {
  const h = harness([
    { status: 'preparing', job_id: 'j2', mode: 'background', segments: [seg(0)] },
    { status: 'ready', audio_url: 'https://audio.example/audio/rev/b.mp3' },
  ]);
  h.button.fire('click');
  await h.settle();
  assert.equal(h.root.attrs['data-state'], 'waiting');
  assert.notEqual(h.players[0].src, seg(0).url);
  await h.tick();
  assert.equal(h.root.attrs['data-state'], 'idle');
  assert.equal(h.status.textContent, 'The audio is ready');
  h.button.fire('click');
  await h.settle();
  assert.equal(h.players[0].src, 'https://audio.example/audio/rev/b.mp3');
});

test('failures show a message instead of a broken player', async () => {
  for (const status of ['failed', 'quota_exceeded']) {
    const h = harness([{ status, error: 'x' }]);
    h.button.fire('click');
    await h.settle();
    assert.equal(h.root.attrs['data-state'], 'error');
    assert.match(h.status.textContent, /not available/);
  }
});

test('shows the time, the voice and seeks with the arrow keys on the finished file', async () => {
  const h = harness([{ status: 'ready', audio_url: 'https://audio.example/audio/rev/c.mp3', duration_ms: 125000, engine: 'kokoro', voice: 'af_heart' }]);
  h.button.fire('click');
  await h.settle();
  assert.equal(h.root.attrs['data-state'], 'playing');
  assert.equal(h.button.attrs['aria-label'], 'Pause article audio');
  assert.equal(h.meta.textContent, '0:00 / −2:05');
  assert.equal(h.voice.textContent, 'Kokoro · af_heart');

  const key = (k) => ({ key: k, preventDefault() {} });
  h.button.fire('keydown', key('ArrowRight'));
  assert.equal(h.players[0].currentTime, 10);
  assert.equal(h.meta.textContent, '0:10 / −1:55');
  h.button.fire('keydown', key('ArrowLeft'));
  h.button.fire('keydown', key('ArrowLeft'));
  assert.equal(h.players[0].currentTime, 0);

  h.players[0].fire('ended');
  assert.equal(h.root.attrs['data-state'], 'idle');
  assert.equal(h.meta.textContent, '· 2 min');
});
