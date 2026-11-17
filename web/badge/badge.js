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
  var SANS = 'system-ui, -apple-system, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif';
  var THEMES = {
    light: { surface: '#FBF8F2', border: 'rgba(27,26,23,.2)', ink: '#1B1A17', ink2: '#47433B', ink3: '#676155', pending: '#CEC6B5', quiet: '#E3DBC9', rule: '#CDC4B1', focus: '#B3321B' },
    dark: { surface: '#1D1B19', border: 'rgba(237,230,216,.22)', ink: '#EDE6D8', ink2: '#C3BBAC', ink3: '#9D9688', pending: '#3D3A34', quiet: '#25231F', rule: '#36332D', focus: '#FF7A5E' }
  };
  var HAND = 'linear-gradient(currentColor, currentColor) ';
  var HANDS = HAND + '4.75px 1.5px / 1.5px 4.5px no-repeat, ' + HAND + '4.75px 4.75px / 4px 1.5px no-repeat';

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
  var chunks = 0;
  var jobID = '';
  var mode = '';
  var polls = 0;
  var timer = 0;
  var wantPlay = false;
  var spin = null;
  var blink = null;
  var blinkAt = -1;

  function make(tag, css, parent) {
    var el = document.createElement(tag);
    for (var k in css) el.style[k] = css[k];
    if (parent) parent.appendChild(el);
    return el;
  }

  function v(name) {
    return 'var(--pp-' + name + ')';
  }

  var size = touch ? '36px' : '32px';
  var root = make('div', {
    display: 'inline-flex', alignItems: 'center', gap: '10px', height: touch ? '44px' : '40px',
    padding: '0 14px 0 4px', borderRadius: '999px', border: '1px solid ' + v('border'), boxSizing: 'border-box',
    maxWidth: '100%', minWidth: '0', verticalAlign: 'middle', background: v('surface'), color: v('ink'),
    font: '400 13px/1.2 ' + SANS, letterSpacing: 'normal', textTransform: 'none', textAlign: 'left'
  });
  var button = make('button', {
    flex: 'none', width: size, height: size, borderRadius: '50%', border: '0', padding: '0', margin: '0',
    display: 'flex', alignItems: 'center', justifyContent: 'center', cursor: 'pointer', outlineOffset: '2px'
  }, root);
  var glyph = make('span', { display: 'block', boxSizing: 'content-box' }, button);
  var text = make('span', { display: 'flex', alignItems: 'baseline', gap: '6px', whiteSpace: 'nowrap', minWidth: '0', overflow: 'hidden' }, root);
  var status = make('span', { fontSize: '13px', fontWeight: '600', letterSpacing: '-.005em', overflow: 'hidden', textOverflow: 'ellipsis' }, text);
  var meta = make('span', { fontFamily: MONO, fontSize: '11.5px', color: v('ink3') }, text);
  var wave = make('span', { display: 'flex', alignItems: 'center', gap: '2px', height: '20px', flex: 'none' }, root);
  var bars = BARS.map(function (h) {
    return make('span', { display: 'block', width: '3px', height: h + 'px', borderRadius: '1px', background: v('ink3'), transition: 'background-color .25s' }, wave);
  });
  var voice = make('span', { display: 'none', fontFamily: MONO, fontSize: '11px', color: v('ink3'), paddingLeft: '10px', borderLeft: '1px solid ' + v('rule'), whiteSpace: 'nowrap' }, root);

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
    s.background = kind === 'clock' ? HANDS : 'none';
    if (spin) { spin.cancel(); spin = null; }
    if (kind === 'spin' && glyph.animate) spin = glyph.animate([{ transform: 'rotate(0)' }, { transform: 'rotate(360deg)' }], { duration: 800, iterations: Infinity });
    if (kind === 'clock' || kind === 'err') {
      button.style.background = v('quiet');
      button.style.color = v(kind === 'clock' ? 'ink2' : 'ink3');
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

    var estimate = totalMS;
    if (!estimate && chunks && segments.length) {
      var readyMS = 0;
      for (var k = 0; k < segments.length; k++) readyMS += segments[k].duration_ms + gapMS;
      estimate = readyMS / segments.length * chunks;
    }
    var head = listening && estimate ? Math.min(BARS.length - 1, Math.floor(elapsed / estimate * BARS.length)) : -1;
    var made = BARS.length;
    if (!finalURL && chunks) made = Math.floor(segments.length / chunks * BARS.length);
    else if (!finalURL && state === 'preparing') made = 0;
    bars.forEach(function (b, i) {
      var color = v('ink3');
      if (state === 'error' || state === 'waiting') color = v('pending');
      else if (state === 'preparing') color = v(i < made ? 'ink' : 'pending');
      else if (listening) color = i === head ? ACCENT : v(i < head ? 'ink' : i < made ? 'ink3' : 'pending');
      b.style.background = color;
    });

    var at = state === 'buffering' ? head : -1;
    if (at !== blinkAt) {
      if (blink) blink.cancel();
      blink = at >= 0 && bars[at].animate ? bars[at].animate([{ opacity: 1 }, { opacity: 0.15 }, { opacity: 1 }], { duration: 1000, iterations: Infinity }) : null;
      blinkAt = at;
    }
  }

  function setState(next, note) {
    state = next;
    message = note || '';
    var t = TEXT[next];
    var shown = message || t[0];
    if (status.textContent !== shown) status.textContent = shown;
    status.style.color = next === 'error' || next === 'waiting' ? v('ink2') : '';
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
    chunks = 0;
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
    chunks = res.chunks || chunks;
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
      render();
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

  button.addEventListener('focus', function () {
    var keyboard = true;
    try { keyboard = button.matches(':focus-visible'); } catch (e) {}
    button.style.outline = keyboard ? '2px solid ' + v('focus') : 'none';
  });
  button.addEventListener('blur', function () { button.style.outline = 'none'; });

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

  function theme() {
    var name = script.getAttribute('data-theme');
    if (name !== 'light' && name !== 'dark') {
      name = 'light';
      var parent = root.parentNode;
      var color = typeof getComputedStyle === 'function' && parent && parent.nodeType === 1 ? getComputedStyle(parent).color : '';
      var rgb = color.indexOf('rgb') === 0 && color.match(/[\d.]+/g);
      if (rgb && 0.299 * rgb[0] + 0.587 * rgb[1] + 0.114 * rgb[2] > 150) name = 'dark';
    }
    for (var k in THEMES[name]) root.style.setProperty('--pp-' + k, THEMES[name][k]);
  }

  function lookup() {
    request('GET', '/v1/lookup?site_key=' + encodeURIComponent(siteKey) + '&url=' + encodeURIComponent(pageURL())).then(function (res) {
      describe(res);
      if (res.duration_ms && !totalMS) {
        totalMS = res.duration_ms;
        render();
      }
    }).catch(function () {});
  }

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
    theme();
    setState('idle');
    if (script.getAttribute('data-lookup') !== 'off') lookup();
  }

  if (document.body) mount();
  else document.addEventListener('DOMContentLoaded', mount);
})();
