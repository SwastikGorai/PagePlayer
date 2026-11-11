(function () {
  'use strict';

  var VERSION = '1';
  var FAST_POLL = 1000;
  var SLOW_POLL = 5000;
  var BACKGROUND_POLL = 10000;
  var FAST_POLLS = 60;

  var script = document.currentScript || document.querySelector('script[data-site-key]');
  if (!script) return;
  var siteKey = script.getAttribute('data-site-key');
  if (!siteKey) return;
  var api = (script.getAttribute('data-api') || new URL(script.src, location.href).origin).replace(/\/$/, '');
  var label = script.getAttribute('data-label') || 'Listen to this article';

  var players = [new Audio(), new Audio()];
  var active = 0;
  var state = 'idle';
  var segments = [];
  var index = 0;
  var finalURL = '';
  var onFinal = false;
  var gapMS = 0;
  var jobID = '';
  var mode = '';
  var polls = 0;
  var timer = 0;
  var wantPlay = false;

  var root = document.createElement('div');
  var button = document.createElement('button');
  var status = document.createElement('span');
  root.className = 'pageplayer';
  root.setAttribute('role', 'group');
  root.setAttribute('aria-label', 'Article audio player');
  button.type = 'button';
  status.setAttribute('role', 'status');
  status.setAttribute('aria-live', 'polite');
  root.style.display = 'inline-flex';
  root.style.alignItems = 'center';
  root.style.gap = '0.6em';
  root.style.font = 'inherit';
  button.style.font = 'inherit';
  button.style.cursor = 'pointer';
  button.style.padding = '0.45em 0.9em';
  button.style.border = '1px solid currentColor';
  button.style.borderRadius = '999px';
  button.style.background = 'transparent';
  button.style.color = 'inherit';
  status.style.fontSize = '0.9em';
  status.style.opacity = '0.8';
  root.appendChild(button);
  root.appendChild(status);

  var TEXT = {
    idle: [label, ''],
    preparing: ['Preparing…', 'Preparing the audio'],
    waiting: [label, 'The audio is being prepared and will be ready in a few minutes'],
    playing: ['Pause', 'Playing'],
    paused: ['Play', 'Paused'],
    buffering: ['Pause', 'Buffering'],
    blocked: ['Play', 'Tap play to start'],
    error: [label, 'Audio is not available for this page']
  };

  function setState(next, message) {
    state = next;
    button.textContent = TEXT[next][0];
    button.setAttribute('aria-label', next === 'idle' || next === 'error' || next === 'waiting' ? label : TEXT[next][0] + ' article audio');
    button.setAttribute('aria-busy', next === 'preparing' || next === 'buffering' ? 'true' : 'false');
    status.textContent = message || TEXT[next][1];
    root.setAttribute('data-state', next);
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

  function failed(message) {
    clearTimeout(timer);
    wantPlay = false;
    players.forEach(function (p) { p.pause(); });
    setState('error', message);
  }

  function handle(res) {
    if (res.status === 'ready') {
      finalURL = res.audio_url;
      if (state === 'preparing' || state === 'buffering') playFinal(state === 'buffering' ? offsetAfter(index - 1) : 0);
      else if (state === 'waiting') setState('idle', 'The audio is ready');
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

  players.forEach(function (p) {
    p.addEventListener('ended', function () { ended(p); });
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
