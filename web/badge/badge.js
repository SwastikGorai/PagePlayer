(function () {
  'use strict';

  var VERSION = '1';
  var FAST_POLL = 1000;
  var SLOW_POLL = 5000;
  var BACKGROUND_POLL = 10000;
  var FAST_POLLS = 60;
  var SEEK_SECONDS = 10;
  var BARS = [8, 12, 16, 10, 18, 14, 9, 13, 17, 11, 7, 15, 18, 12, 10, 16, 8, 14, 11, 17, 9, 13, 15, 10];
  var ACCENT = 'var(--pageplayer-accent, #E8462A)';
  var ON_ACCENT = '#FFF8F0';
  var MONO = 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace';

  var script = document.currentScript || document.querySelector('script[data-site-key]');
  if (!script) return;
  var siteKey = script.getAttribute('data-site-key');
  if (!siteKey) return;
  var api = (script.getAttribute('data-api') || new URL(script.src, location.href).origin).replace(/\/$/, '');
  var label = script.getAttribute('data-label') || 'Listen';
  var media = function (q) { return typeof matchMedia === 'function' && matchMedia(q).matches; };
  var touch = media('(pointer: coarse)');
  var narrow = media('(max-width: 479px)');

  var players = [new Audio(), new Audio()];
  var active = 0;
  var state = 'idle';
  var message = '';
  var segments = [];
  var index = 0;
  var finalURL = '';
  var onFinal = false;
  var gapMS = 0;
  var totalMS = 0;
  var jobID = '';
  var mode = '';
  var polls = 0;
  var timer = 0;
  var wantPlay = false;
  var spin = null;

  function make(tag, css, parent) {
    var el = document.createElement(tag);
    for (var k in css) el.style[k] = css[k];
    if (parent) parent.appendChild(el);
    return el;
  }

  function faint(el, prop, pct) {
    el.style[prop] = 'color-mix(in srgb, currentColor ' + pct + '%, transparent)';
  }

  var size = touch ? '36px' : '32px';
  var root = make('div', {
    display: 'inline-flex', alignItems: 'center', gap: '10px', height: touch ? '44px' : '40px',
    padding: '0 14px 0 4px', borderRadius: '999px', border: '1px solid currentColor', boxSizing: 'border-box',
    maxWidth: '100%', minWidth: '0', verticalAlign: 'middle', lineHeight: '1.2', font: 'inherit'
  });
  faint(root, 'borderColor', 22);
  var button = make('button', {
    flex: 'none', width: size, height: size, borderRadius: '50%', border: '0', padding: '0', margin: '0',
    display: 'flex', alignItems: 'center', justifyContent: 'center', cursor: 'pointer'
  }, root);
  var glyph = make('span', { display: 'block', boxSizing: 'content-box' }, button);
  var text = make('span', { display: 'flex', alignItems: 'baseline', gap: '6px', whiteSpace: 'nowrap', minWidth: '0', overflow: 'hidden' }, root);
  var status = make('span', { fontSize: '13px', fontWeight: '600', overflow: 'hidden', textOverflow: 'ellipsis' }, text);
  var meta = make('span', { fontFamily: MONO, fontSize: '11.5px', opacity: '0.65' }, text);
  var wave = make('span', { display: 'flex', alignItems: 'center', gap: '2px', height: '20px', flex: 'none' }, root);
  var bars = BARS.map(function (h) {
    return make('span', { display: 'block', width: '3px', height: h + 'px', borderRadius: '1px', background: 'currentColor', transition: 'opacity .25s, background-color .25s' }, wave);
  });
  var voice = make('span', { display: 'none', fontFamily: MONO, fontSize: '11px', paddingLeft: '10px', borderLeft: '1px solid currentColor', whiteSpace: 'nowrap' }, root);
  faint(voice, 'color', 65);
  faint(voice, 'borderLeftColor', 25);

  root.className = 'pageplayer';
  root.setAttribute('role', 'group');
  root.setAttribute('aria-label', 'Article audio player');
  button.type = 'button';
  status.setAttribute('role', 'status');
  status.setAttribute('aria-live', 'polite');
  meta.setAttribute('aria-hidden', 'true');
  wave.setAttribute('aria-hidden', 'true');

  var TEXT = {
    idle: [label, 'Listen to this article', 'play'],
    preparing: ['Preparing audio…', 'Preparing the article audio', 'spin'],
    waiting: ['Audio ready in a few minutes', 'The audio is being prepared', 'clock'],
    playing: ['Playing', 'Pause article audio', 'pause'],
    paused: ['Paused', 'Play article audio', 'play'],
    buffering: ['Buffering…', 'Pause article audio', 'pause'],
    blocked: ['Tap play to start', 'Play article audio', 'play'],
    error: ['Audio not available', 'Try loading the article audio again', 'err']
  };

  var ring = function (w) { return w + ' solid currentColor'; };
  var GLYPHS = {
    play: ['0', '0', '3px', '6px solid transparent', '0', '6px solid transparent', '10px solid currentColor', '0'],
    pause: ['3px', '11px', '0', '0', '3px solid currentColor', '0', '3px solid currentColor', '0'],
    spin: ['9px', '9px', '0', ring('2px'), '2px solid transparent', ring('2px'), ring('2px'), '50%'],
    clock: ['11px', '11px', '0', ring('1.5px'), ring('1.5px'), ring('1.5px'), ring('1.5px'), '50%'],
    err: ['10px', '0', '0', ring('2px'), '0', '0', '0', '0']
  };

  function draw(kind) {
    var g = GLYPHS[kind];
    var s = glyph.style;
    s.width = g[0]; s.height = g[1]; s.marginLeft = g[2];
    s.borderTop = g[3]; s.borderRight = g[4]; s.borderBottom = g[5]; s.borderLeft = g[6]; s.borderRadius = g[7];
    if (spin) { spin.cancel(); spin = null; }
    if (kind === 'spin' && glyph.animate) spin = glyph.animate([{ transform: 'rotate(0)' }, { transform: 'rotate(360deg)' }], { duration: 800, iterations: Infinity });
    var quiet = kind === 'clock' || kind === 'err';
    if (quiet) {
      faint(button, 'background', 12);
      button.style.color = 'inherit';
    } else {
      button.style.background = ACCENT;
      button.style.color = ON_ACCENT;
    }
  }

  function clock(ms) {
    var s = Math.max(0, Math.round(ms / 1000));
    var sec = s % 60;
    return Math.floor(s / 60) + ':' + (sec < 10 ? '0' : '') + sec;
  }

  function elapsedMS() {
    var ms = (players[active].currentTime || 0) * 1000;
    if (onFinal) return ms;
    for (var k = 0; k < index && k < segments.length; k++) ms += segments[k].duration_ms + gapMS;
    return ms;
  }

  function render() {
    var listening = state === 'playing' || state === 'paused' || state === 'buffering' || state === 'blocked';
    var elapsed = listening ? elapsedMS() : 0;
    var info = '';
    if (state === 'idle' && totalMS) info = '· ' + Math.max(1, Math.round(totalMS / 60000)) + ' min';
    else if (state === 'buffering' || (listening && !totalMS)) info = clock(elapsed);
    else if (listening) info = clock(elapsed) + ' / −' + clock(totalMS - elapsed);
    if (meta.textContent !== info) meta.textContent = info;

    var head = listening && totalMS ? Math.min(BARS.length - 1, Math.floor(elapsed / totalMS * BARS.length)) : -1;
    var rest = state === 'preparing' || state === 'waiting' || state === 'error' ? '0.18' : '0.35';
    bars.forEach(function (b, i) {
      b.style.background = i === head ? ACCENT : 'currentColor';
      b.style.opacity = i <= head ? '1' : rest;
    });
  }

  function setState(next, note) {
    state = next;
    message = note || '';
    var t = TEXT[next];
    var shown = message || t[0];
    if (status.textContent !== shown) status.textContent = shown;
    button.setAttribute('aria-label', t[1]);
    button.setAttribute('aria-busy', next === 'preparing' || next === 'buffering' ? 'true' : 'false');
    root.setAttribute('data-state', next);
    draw(t[2]);
    render();
  }

  function pageURL() {
    var link = document.querySelector('link[rel="canonical"]');
    return (link && link.href) || location.href.split('#')[0];
  }

  function request(method, path, body) {
    return fetch(api + path, {
      method: method,
      headers: body ? { 'Content-Type': 'application/json' } : {},
      body: body ? JSON.stringify(body) : undefined
    }).then(function (resp) {
      return resp.json().then(function (data) {
        if (!resp.ok) throw new Error(data.error || 'HTTP ' + resp.status);
        return data;
      });
    });
  }

  function silentClip() {
    var samples = 400;
    var bytes = new Uint8Array(44 + samples);
    var view = new DataView(bytes.buffer);
    var text = function (at, s) { for (var i = 0; i < s.length; i++) bytes[at + i] = s.charCodeAt(i); };
    text(0, 'RIFF'); view.setUint32(4, 36 + samples, true); text(8, 'WAVEfmt ');
    view.setUint32(16, 16, true); view.setUint16(20, 1, true); view.setUint16(22, 1, true);
    view.setUint32(24, 8000, true); view.setUint32(28, 8000, true); view.setUint16(32, 1, true); view.setUint16(34, 8, true);
    text(36, 'data'); view.setUint32(40, samples, true);
    for (var i = 44; i < bytes.length; i++) bytes[i] = 128;
    return URL.createObjectURL(new Blob([bytes], { type: 'audio/wav' }));
  }

  function unlock() {
    var clip = silentClip();
    players.forEach(function (p) {
      p.src = clip;
      var attempt = p.play();
      if (attempt && attempt.catch) attempt.catch(function () {});
    });
  }

  function load(player, url) {
    if (player.pageplayerURL !== url) {
      player.pageplayerURL = url;
      player.preload = 'auto';
      player.src = url;
    }
  }

  function play(player) {
    wantPlay = true;
    var attempt = player.play();
    if (attempt && attempt.then) {
      attempt.then(function () {
        if (player === players[active] && wantPlay) setState('playing');
      }).catch(function (err) {
        if (player !== players[active] || !wantPlay) return;
        if (err && err.name === 'NotAllowedError') {
          wantPlay = false;
          setState('blocked');
        }
      });
    } else {
      setState('playing');
    }
  }

  function playSegment(i) {
    index = i;
    load(players[active], segments[i].url);
    if (segments[i + 1]) load(players[1 - active], segments[i + 1].url);
    play(players[active]);
  }

  function offsetAfter(i) {
    var ms = 0;
    for (var k = 0; k <= i; k++) ms += segments[k].duration_ms + gapMS;
    return ms / 1000;
  }

  function playFinal(seconds) {
    var player = players[active];
    onFinal = true;
    clearTimeout(timer);
    load(player, finalURL);
    if (seconds > 0) {
      var seek = function () {
        player.removeEventListener('loadedmetadata', seek);
        player.currentTime = seconds;
      };
      if (player.readyState >= 1) player.currentTime = seconds;
      else player.addEventListener('loadedmetadata', seek);
    }
    play(player);
  }

  function ended(player) {
    if (player !== players[active] || state === 'idle' || state === 'preparing') return;
    if (onFinal) {
      reset();
      return;
    }
    if (finalURL) {
      playFinal(offsetAfter(index));
      return;
    }
    index += 1;
    active = 1 - active;
    if (segments[index]) playSegment(index);
    else setState('buffering');
  }

  function reset() {
    clearTimeout(timer);
    wantPlay = false;
    onFinal = false;
    segments = [];
    index = 0;
    finalURL = '';
    jobID = '';
    polls = 0;
    setState('idle');
  }

  function failed(note) {
    clearTimeout(timer);
    wantPlay = false;
    players.forEach(function (p) { p.pause(); });
    setState('error', note);
  }

  function describe(res) {
    if (!res.engine || narrow) return;
    voice.textContent = res.engine.charAt(0).toUpperCase() + res.engine.slice(1) + (res.voice ? ' · ' + res.voice : '');
    voice.style.display = 'block';
  }

  function handle(res) {
    describe(res);
    if (res.status === 'ready') {
      finalURL = res.audio_url;
      totalMS = res.duration_ms || totalMS;
      if (state === 'preparing' || state === 'buffering') playFinal(state === 'buffering' ? offsetAfter(index - 1) : 0);
      else if (state === 'waiting') setState('idle', 'The audio is ready');
      else render();
      return;
    }
    if (res.status !== 'preparing') {
      failed(res.status === 'quota_exceeded' ? 'Audio is not available right now' : '');
      return;
    }
    jobID = res.job_id;
    mode = res.mode;
    gapMS = res.gap_ms || 0;
    if (mode === 'background') {
      setState('waiting');
    } else {
      var ready = res.segments || [];
      var contiguous = [];
      for (var i = 0; i < ready.length && ready[i].index === i; i++) contiguous.push(ready[i]);
      if (contiguous.length > segments.length) segments = contiguous;
      if (state === 'preparing' && segments.length) playSegment(0);
      else if (state === 'buffering' && segments[index]) playSegment(index);
      else if (segments[index + 1]) load(players[1 - active], segments[index + 1].url);
    }
    polls += 1;
    var wait = mode === 'background' ? BACKGROUND_POLL : (segments.length || polls > FAST_POLLS ? Math.min(SLOW_POLL, FAST_POLL * Math.pow(1.5, segments.length)) : FAST_POLL);
    if (state === 'buffering' || state === 'preparing') wait = Math.min(wait, polls > FAST_POLLS ? SLOW_POLL : FAST_POLL);
    timer = setTimeout(poll, wait);
  }

  function poll() {
    request('GET', '/v1/jobs/' + encodeURIComponent(jobID)).then(handle).catch(function () {
      timer = setTimeout(poll, SLOW_POLL);
    });
  }

  function start() {
    setState('preparing');
    request('POST', '/v1/resolve', { site_key: siteKey, url: pageURL(), v: VERSION }).then(handle).catch(function () {
      failed('');
    });
  }

  button.addEventListener('click', function () {
    var player = players[active];
    if (state === 'idle' && finalURL) {
      unlock();
      playFinal(0);
    } else if (state === 'idle' || state === 'error') {
      unlock();
      start();
    } else if (state === 'playing' || state === 'buffering') {
      wantPlay = false;
      player.pause();
      setState('paused');
    } else if (state === 'paused' || state === 'blocked') {
      if (!onFinal && !segments[index]) {
        wantPlay = true;
        setState('buffering');
      } else {
        play(player);
      }
    }
  });

  button.addEventListener('keydown', function (e) {
    if (!e || (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') || !onFinal) return;
    e.preventDefault();
    var player = players[active];
    var end = player.duration || totalMS / 1000 || Infinity;
    player.currentTime = Math.max(0, Math.min(end, (player.currentTime || 0) + (e.key === 'ArrowLeft' ? -SEEK_SECONDS : SEEK_SECONDS)));
    render();
  });

  players.forEach(function (p) {
    p.addEventListener('ended', function () { ended(p); });
    p.addEventListener('timeupdate', function () {
      if (p === players[active]) render();
    });
    p.addEventListener('waiting', function () {
      if (p === players[active] && state === 'playing') setState('buffering');
    });
    p.addEventListener('playing', function () {
      if (p === players[active] && wantPlay) setState('playing');
    });
    p.addEventListener('error', function () {
      if (p === players[active] && p.pageplayerURL && (state === 'playing' || state === 'buffering')) failed('');
    });
  });

  function mount() {
    var selector = script.getAttribute('data-target');
    var target = selector && document.querySelector(selector);
    if (target) {
      target.appendChild(root);
    } else if (script.parentNode && script.parentNode !== document.head) {
      script.parentNode.insertBefore(root, script);
    } else {
      var host = document.querySelector('article') || document.querySelector('main') || document.body;
      host.insertBefore(root, host.firstChild);
    }
    setState('idle');
  }

  if (document.body) mount();
  else document.addEventListener('DOMContentLoaded', mount);
})();
