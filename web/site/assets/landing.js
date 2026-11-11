import { reduced, mss, esc } from './site.js';
import { icon } from './icons.js';
import { createBadge } from './ppbadge.js';
import { mountPlayground } from './playground.js';

const $ = (sel) => document.querySelector(sel);
const pad = (n, l = 2) => String(n).padStart(l, '0');
const clock = (ms) => {
  const d = new Date(ms);
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}.${pad(d.getMilliseconds(), 3)}`;
};

const BLOCK_STYLE = {
  i: 'background:var(--ink)', r: 'background:var(--accent)', g: 'background:var(--pending)', m: 'background:var(--ink-3)',
  t: 'background:var(--teal-wash);border:1.5px solid var(--teal)', x: 'border:1.5px dashed var(--ink-3)',
};
const blocks = (pattern, heights) => `<div class="blocks" aria-hidden="true">${[...pattern].map((ch, i) => `<span style="height:${heights[i % heights.length]}px;${BLOCK_STYLE[ch]}"></span>`).join('')}</div>`;

/* ---------- 1 hero ---------- */

const FALLBACK_TIMINGS = [{ paragraph: 0, start: 0, end: 16.5 }, { paragraph: 1, start: 16.5, end: 28 }, { paragraph: 2, start: 28, end: 41 }];
const CHUNKS = 5;
const AUDIO_NOTE = 'Space or Enter plays · ← → seeks 10 s · this badge is a demo with recorded audio';
const SILENT_NOTE = 'Demo audio: /audio/hero.mp3 not found, so timing is simulated in silence.';

function hero() {
  const paras = [...document.querySelectorAll('.hero-body p')];
  const words = paras.map((p) => p.textContent).join(' ').trim().split(/\s+/).length;
  const logEl = $('#pp-log');
  const noteEl = $('#pp-hint');
  const emptyLog = logEl.innerHTML;
  const s = { hs: 'idle', filled: 0, t: 0, dur: 51, activeP: -1 };
  let timers = [];
  let tick;
  let audio;
  let audioBad = false;
  let real = false;
  let simT = 0;
  let t0 = 0;
  let timings = null;

  const badge = createBadge($('#pp-hero-badge'), { onToggle: toggle, onSeek: seek });
  const narrow = matchMedia('(max-width: 699px)');
  narrow.addEventListener('change', render);

  function render() {
    const playing = s.hs === 'playing' || s.hs === 'paused';
    const playhead = playing ? Math.min(23, Math.floor((s.t / s.dur) * 24)) : -1;
    const resting = s.hs === 'idle' || s.hs === 'ended';
    badge.set({
      state: resting ? 'idle' : playing && playhead >= s.filled ? 'buffering' : s.hs,
      filled: resting ? 24 : s.filled,
      playhead,
      elapsed: mss(s.t),
      remaining: mss(s.dur - s.t),
      duration: `${Math.max(1, Math.round(s.dur / 60))} min`,
      size: narrow.matches ? 'touch' : 'desktop',
    });
    paras.forEach((p, i) => p.classList.toggle('reading', i === s.activeP));
  }

  function log(verb, msg, offset) {
    if (logEl.firstElementChild?.tagName === 'P') logEl.innerHTML = '';
    logEl.insertAdjacentHTML('beforeend', `<div><span class="t">${clock(t0 + offset)}</span><span class="v ${verb}">${verb}</span><span class="m">${esc(msg)}</span></div>`);
    while (logEl.children.length > 11) logEl.firstElementChild.remove();
  }

  function stop() {
    timers.forEach(clearTimeout);
    timers = [];
    clearInterval(tick);
    audio?.pause();
  }

  function start() {
    stop();
    t0 = Date.now();
    simT = 0;
    Object.assign(s, { hs: 'preparing', filled: 0, t: 0, activeP: -1 });
    logEl.innerHTML = emptyLog;
    if (!audio) {
      audio = new Audio();
      audio.preload = 'auto';
      audio.addEventListener('error', () => { audioBad = true; });
      audio.addEventListener('ended', end);
      audio.src = 'audio/hero.mp3';
      audio.load();
    }
    if (!timings) {
      fetch('audio/hero-timings.json').then((r) => (r.ok ? r.json() : null)).then((j) => {
        if (Array.isArray(j) && j.length) timings = j;
      }).catch(() => {});
    }
    const steps = [
      [0, 'resolve', '{site_key, url} → preparing'],
      [266, 'fetch', '200 OK · 18 KB · canonical ✓'],
      [398, 'extract', `${words} words · 3 paragraphs`],
      [520, 'chunk', `${CHUNKS} chunks · chunk 0 = first sentence`],
      [1790, 'tts', 'chunk 0 ready (first sentence)'],
      [2096, 'play', '▶ first audio'],
    ];
    steps.forEach(([offset, verb, msg]) => timers.push(setTimeout(() => {
      log(verb, msg, offset);
      if (verb === 'tts') s.filled = Math.round(24 / CHUNKS);
      if (verb === 'play') play();
      render();
    }, offset)));
    for (let k = 1; k < CHUNKS; k++) {
      const offset = 2096 + k * 1400;
      timers.push(setTimeout(() => {
        log('tts', `chunk ${k} ready`, offset);
        s.filled = Math.round(((k + 1) / CHUNKS) * 24);
        render();
        if (k === CHUNKS - 1) timers.push(setTimeout(() => log('stitch', `${CHUNKS} chunks → hero.mp3 · stored`, offset + 320), 320));
      }, offset));
    }
    render();
  }

  function play() {
    const tl = timings || FALLBACK_TIMINGS;
    real = !audioBad && audio.readyState >= 2;
    s.dur = tl[tl.length - 1].end;
    if (real) {
      if (isFinite(audio.duration)) s.dur = audio.duration;
      audio.currentTime = 0;
      audio.play().catch(() => { real = false; noteEl.textContent = SILENT_NOTE; });
    }
    noteEl.textContent = real ? AUDIO_NOTE : SILENT_NOTE;
    s.hs = 'playing';
    let last = Date.now();
    tick = setInterval(() => {
      const now = Date.now();
      const dt = (now - last) / 1000;
      last = now;
      if (s.hs !== 'playing') return;
      if (!real) simT += dt;
      const t = real ? audio.currentTime : simT;
      if (t >= s.dur) return end();
      const seg = (timings || FALLBACK_TIMINGS).find((x) => t >= x.start && t < x.end);
      const p = seg ? seg.paragraph : -1;
      if (p !== s.activeP && p > 0) log('read', `¶${p + 1}`, now - t0);
      s.t = t;
      s.activeP = p;
      render();
    }, 100);
  }

  function end() {
    if (s.hs === 'ended') return;
    stop();
    Object.assign(s, { hs: 'ended', activeP: -1, t: 0 });
    log('end', 'cached · next visit: 0 TTS calls', Date.now() - t0);
    render();
  }

  function toggle() {
    if (s.hs === 'idle' || s.hs === 'ended') return start();
    if (s.hs === 'playing') {
      if (real) audio.pause();
      s.hs = 'paused';
    } else if (s.hs === 'paused') {
      if (real) audio.play();
      s.hs = 'playing';
    } else if (s.hs === 'preparing') {
      stop();
      s.hs = 'idle';
      logEl.innerHTML = emptyLog;
    }
    render();
  }

  function seek(delta) {
    if (s.hs !== 'playing' && s.hs !== 'paused') return;
    s.t = Math.min(Math.max(0, s.t + delta), s.dur - 0.5);
    if (real) audio.currentTime = s.t;
    else simT = s.t;
    render();
  }

  render();
}

/* ---------- 2 three ways ---------- */

const WAY_HEIGHTS = [10, 16, 22, 14, 26, 18, 12, 20, 24, 15, 9, 19, 23, 13];
const WAYS = [
  ['Readers listen.', 'One badge on every article. Keyboard-accessible, loads async, about 3 KB gzipped.', 'Built · phone testing open', 'iiiiiirmmmmmmm'],
  ['Podcast apps subscribe.', 'A real RSS feed with exact enclosure lengths, durations and stable GUIDs.', 'Built · validators not run yet', 'iiiiiiiiiiiiii'],
  ['You pay for TTS once.', 'Same article, same voice: zero TTS calls on repeat.', 'Built · Phase 2', 'tttttttttttttt'],
];

function ways() {
  $('#pp-ways').innerHTML = WAYS.map(([title, body, tag, pattern]) => `<div>${blocks(pattern, WAY_HEIGHTS)}<h3>${title}</h3><p>${body}</p><p class="tag">${tag}</p></div>`).join('');
}

/* ---------- 4 how it works ---------- */

const STOPS = [
  ['Badge', 'browser', 'Sends only {site_key, url}. About 3 KB gzipped, loaded async, never blocks the host page.', ['mouse-pointer-click']],
  ['Go API', 'podcastd serve', 'Answers POST /v1/resolve and serves /audio/*. One Go binary runs the API and the worker in the same process.', ['server']],
  ['Postgres', 'state + queue', 'The only datastore, and the queue. A claim is one short transaction; after that only a lease guards the job.', ['database']],
  ['Go Worker', 'same process', 'Claims jobs with FOR UPDATE SKIP LOCKED. Makes the short first chunk before anything else, and lets visitor jobs jump ahead of pre-warm work.', ['hard-hat']],
  ['Fetcher', 'SSRF guard', 'Only your registered domains. Private, loopback and metadata IPs blocked, re-checked on every redirect.', ['shield-check']],
  ['Extractor', 'readability-style', 'Pulls the article out of the page, honours rel=canonical, and refuses to spend TTS on non-articles.', ['scan-text']],
  ['Normalizer', 'clean text', 'Turns extracted HTML into plain, speakable text the same way every time, so an unchanged article hashes the same.', ['pilcrow']],
  ['Chunker', '¶ → chunks', 'Paragraphs first, then chunks. Each chunk is keyed by hash(chunk text) + voice profile, and depends only on its own paragraph.', ['scissors']],
  ['Provider pool', 'concurrency', 'The single concurrency authority. Routes to the least-loaded ready sidecar; 503 with Retry-After means "wait", not "fail".', ['network']],
  ['TTS sidecar', 'Kokoro | Chatterbox', 'OpenAI-compatible /v1/audio/speech. One engine per process. Weights fetched once, then runs fully offline.', ['audio-lines']],
  ['ffmpeg', 'encode + stitch', 'Encodes each chunk as MP3. The chunks are then joined into one MP3 per article revision.', ['git-merge']],
  ['Garage', 'S3-compatible', 'Stores the audio. Garage runs locally by default; R2, MinIO or S3 are a configuration change.', ['hard-drive']],
  ['/audio/*', 'immutable URLs', 'CDN-friendly URLs that never change once published.', ['globe', 'music']],
  ['Badge', 'plays', 'The visitor hears the article. Playback can start on chunk 0 while the rest is still being made.', ['circle-play']],
  ['/feed/{slug}.xml', 'RSS', 'Exact enclosure lengths, itunes:duration, stable GUIDs, episodes labelled AI-narrated.', ['rss']],
  ['Podcast apps', 'subscribe', 'Apple Podcasts, Spotify or any podcast app. Your articles, as a show.', ['podcast']],
];
const FEED = 14;
const R = 29, X0 = 22, X1 = 226, RUN = X1 - X0, ROW = RUN + Math.PI * R, ROWS = 9;
const rowY = (k) => 22 + 58 * k;
const POS = [[0, .12], [0, .7], [1, .42], [2, .22], [2, .88], [3, .08], [3, .62], [4, .5], [5, .18], [5, .74], [6, .34], [6, .94], [7, .16], [7, .7], [8, .28], [8, .86]];
const stopLen = (i) => POS[i][0] * ROW + POS[i][1] * RUN;

function point(len) {
  const k = Math.min(ROWS - 1, Math.floor(len / ROW));
  const rem = len - k * ROW;
  const y = rowY(k);
  const ltr = k % 2 === 0;
  if (rem <= RUN || k === ROWS - 1) return [ltr ? X0 + Math.min(rem, RUN) : X1 - Math.min(rem, RUN), y];
  const a = (rem - RUN) / R;
  return [ltr ? X1 + R * Math.sin(a) : X0 - R * Math.sin(a), y + R - R * Math.cos(a)];
}

function snakePath(from, to) {
  let d = '';
  for (let k = from; k < to; k++) {
    const ltr = k % 2 === 0;
    d += (k === from ? `M${ltr ? X0 : X1} ${rowY(k)} ` : '') + `H${ltr ? X1 : X0} `;
    if (k < to - 1) d += `A${R} ${R} 0 0 ${ltr ? 1 : 0} ${ltr ? X1 : X0} ${rowY(k + 1)} `;
  }
  return d;
}

function how() {
  const iconBox = (names) => `<span class="ibox${names.length > 1 ? ' two' : ''}" aria-hidden="true">${names.map(icon).join('')}</span>`;
  const branch = (i) => (i >= FEED ? ' branch-stop' : '');

  $('#pp-stops').innerHTML = STOPS.map(([label, sub, note, icons], i) => `<li id="pp-stop-${i}" class="${i === FEED ? 'fork' : ''}">
    <span class="num">${pad(i + 1)}</span>
    <div>${i === FEED ? '<p class="fork-head">Branch · the podcast feed</p>' : ''}
      <div class="head">${iconBox(icons)}<h3>${label}</h3><span class="sub">${sub}</span></div>
      <p class="note">${esc(note)}</p>
    </div></li>`).join('');

  $('#pp-snake').innerHTML = `<svg viewBox="0 0 250 524" width="250" height="524" aria-hidden="true">
      <path d="${snakePath(0, ROWS - 1)}"/>
      <path class="br" d="M${X0} ${rowY(ROWS - 2)} A${R} ${R} 0 0 0 ${X0} ${rowY(ROWS - 1)} H${X1}"/>
      <path class="trail" d="${snakePath(0, ROWS)}"/><circle r="5" cx="22" cy="22"/>
    </svg>` + STOPS.map(([label, , , icons], i) => {
    const [x, y] = point(stopLen(i));
    const side = x < 70 ? 'left:0' : x > 180 ? 'right:0' : `left:${15 - label.length * 3}px`;
    return `<button type="button" class="stop-btn${branch(i)}" data-i="${i}" aria-label="${i + 1}. ${label}" style="left:${x - 15}px;top:${y - 15}px">${iconBox(icons)}<em style="${side}">${label}</em></button>`;
  }).join('');

  $('#pp-strip').innerHTML = `<div>${STOPS.map((_, i) => `<i class="${branch(i).trim()}"></i>`).join('')}</div><p></p>`;

  const items = [...document.querySelectorAll('#pp-stops > li')];
  const buttons = [...document.querySelectorAll('.stop-btn')];
  const strip = [...document.querySelectorAll('#pp-strip i')];
  const stripLabel = $('#pp-strip p');
  const trail = $('#pp-snake .trail');
  const dot = $('#pp-snake circle');
  let active = -2;

  buttons.forEach((b) => b.addEventListener('click', () => {
    const top = items[+b.dataset.i].getBoundingClientRect().top + scrollY - innerHeight * 0.38;
    scrollTo({ top, behavior: reduced() ? 'auto' : 'smooth' });
  }));

  function update() {
    const anchor = innerHeight * 0.42;
    const tops = items.map((e) => e.getBoundingClientRect().top);
    let i = -1;
    tops.forEach((top, k) => { if (top <= anchor) i = k; });
    if (i < 0) {
      trail.style.strokeDasharray = '0 99999';
      dot.style.opacity = 0;
    } else {
      const next = i + 1 < tops.length ? tops[i + 1] : tops[i] + items[i].offsetHeight;
      const f = Math.min(1, Math.max(0, (anchor - tops[i]) / (next - tops[i])));
      const len = i + 1 < tops.length ? stopLen(i) + f * (stopLen(i + 1) - stopLen(i)) : stopLen(i);
      const [x, y] = point(len);
      trail.style.strokeDasharray = len + ' 99999';
      dot.setAttribute('cx', x);
      dot.setAttribute('cy', y);
      dot.style.opacity = 1;
    }
    if (i === active) return;
    active = i;
    [items, buttons, strip].forEach((list) => list.forEach((el, k) => {
      el.classList.toggle('active', k === i);
      el.classList.toggle('visited', k < i);
    }));
    buttons.forEach((b, k) => b.setAttribute('aria-current', k === i ? 'step' : 'false'));
    stripLabel.textContent = i >= 0 ? `${pad(i + 1)} / 16 · ${STOPS[i][0]}` : '01 / 16 · scroll to follow the request';
  }

  let frame = 0;
  const schedule = () => { frame ||= requestAnimationFrame(() => { frame = 0; update(); }); };
  addEventListener('scroll', schedule, { passive: true });
  addEventListener('resize', schedule);
  update();
}

/* ---------- 5 voices ---------- */

function voices() {
  let playing = null;
  let audio = null;
  const buttons = [...document.querySelectorAll('.sample button')];
  const idle = (b) => {
    b.classList.remove('playing');
    b.lastChild.textContent = 'Play sample';
    b.setAttribute('aria-label', `Play ${b.dataset.sample} sample clip`);
  };
  buttons.forEach((b) => b.addEventListener('click', () => {
    audio?.pause();
    buttons.forEach(idle);
    if (playing === b) { playing = null; return; }
    playing = b;
    const id = b.dataset.sample;
    audio = new Audio(`audio/${id}-sample.mp3`);
    audio.addEventListener('ended', () => { idle(b); playing = null; });
    audio.play().then(() => {
      b.classList.add('playing');
      b.lastChild.textContent = 'Stop sample';
      b.setAttribute('aria-label', `Stop ${id} sample clip`);
    }).catch(() => {
      playing = null;
      b.nextElementSibling.textContent = `not uploaded yet: /audio/${id}-sample.mp3`;
    });
  }));
}

/* ---------- 6 self-host ---------- */

const TERM = [
  { cmd: 'git clone https://github.com/SwastikGorai/PagePlayer' },
  { cmd: 'cd PagePlayer' },
  { cmd: 'cp .env.example .env', tail: '   # then set POSTGRES_PASSWORD' },
  { cmd: 'docker compose up' },
  { out: 'postgres     healthy' },
  { out: 'garage       healthy' },
  { out: 'garage-init  exited 0' },
  { out: 'tts-fetch    exited 0', tail: '   (weights cached, runs offline after this)' },
  { out: 'tts          healthy' },
  { out: 'app          healthy', tail: '    → http://localhost:8080' },
];

function terminal() {
  const term = $('#pp-term');
  const pre = term.querySelector('pre');
  const copy = term.querySelector('button');
  const line = (l, text = l.cmd ?? l.out, done = true) => `<span><b class="${l.cmd ? '' : 'ok'}">${l.cmd ? '$ ' : '✔ '}</b>${esc(text)}${done && l.tail ? `<i>${esc(l.tail)}</i>` : ''}${done ? '' : '<span class="caret"></span>'}</span>`;
  const prompt = '<span><b>$ </b><span class="caret"></span></span>';
  const show = (n, typed) => {
    pre.innerHTML = TERM.slice(0, n).map((l) => line(l)).join('') + (typed === undefined ? '' : line(TERM[n], TERM[n].cmd.slice(0, typed), false));
  };
  const finish = () => { pre.innerHTML = TERM.map((l) => line(l)).join('') + prompt; };

  copy.addEventListener('click', () => {
    navigator.clipboard?.writeText(TERM.filter((l) => l.cmd).map((l) => l.cmd).join('\n')).then(() => {
      copy.textContent = 'Copied ✓';
      setTimeout(() => { copy.textContent = 'Copy'; }, 1800);
    }).catch(() => {});
  });

  function type() {
    let n = 0;
    let c = 0;
    const step = () => {
      if (n >= TERM.length) return finish();
      const l = TERM[n];
      if (l.cmd && c < l.cmd.length) {
        show(n, ++c);
        setTimeout(step, 26 + Math.random() * 30);
      } else {
        n++;
        c = 0;
        show(n, TERM[n]?.cmd ? 0 : undefined);
        setTimeout(step, l.cmd ? 380 : 420);
      }
    };
    setTimeout(step, 300);
  }

  if (reduced()) return finish();
  const io = new IntersectionObserver((entries) => {
    if (!entries.some((e) => e.isIntersecting)) return;
    io.disconnect();
    type();
  }, { threshold: 0.35 });
  io.observe(term);
}

/* ---------- 7 principles ---------- */

const PRINCIPLE_HEIGHTS = [12, 18, 24, 15, 21, 26, 14];
const PRINCIPLES = [
  ['Zero TTS calls on repeat', 'ttttttt', 2],
  ['Edits regenerate only what changed', 'tttittt', 2],
  ['Visitors jump ahead of background work', 'rgggggg', 5],
  ["Crash-safe: dead workers' jobs are recovered, finished chunks reused", 'tttxggg', 5],
  ['SSRF-guarded fetching', 'iiixiii', 3],
  ['No TTS spent on non-articles or duplicate URLs (rel=canonical, tracking params stripped)', 'iiixxxx', 3],
  ['Per-site quotas and daily new-post caps', 'iiiiigg', 6],
  ['Immutable, CDN-friendly audio URLs that never change once published', 'iiiiiii', 6],
];

function principles() {
  $('#pp-princ').innerHTML = PRINCIPLES.map(([text, pattern, phase]) => `<li>${blocks(pattern, PRINCIPLE_HEIGHTS)}<b>${text}</b><small>Built · Phase ${phase}</small></li>`).join('');
}

/* ---------- 8 roadmap, 9 faq ---------- */

const STATUS = { done: 'Done', progress: 'In progress', built: 'Built · checks open', planned: 'Planned' };
const PHASES = [
  ['Repo', 'docker compose up starts app, Postgres, Garage and TTS.', 'done', ['Repo and Docker Compose stack', 'Fresh-clone run verified (about 6.5 minutes with --build)']],
  ['TTS engine', 'Text in, speech out, measured on the target box.', 'progress', ['Done: TTS sidecar with Kokoro and Chatterbox', 'Done: offline weights', 'Done: voice cloning accepted on Chatterbox nano', 'Done: Go client for the sidecar', 'Open: benchmark on the target box', 'Open: ONNX runtime comparison']],
  ['Audio pipeline', 'A long text becomes one stitched MP3; a rerun makes zero TTS calls.', 'built', ['Open: listening test for the seams between chunks']],
  ['Fetch & extract', 'A URL becomes clean article text, fetched safely.', 'built', ['Tested against saved pages and live articles']],
  ['Postgres & queue', 'State survives restarts; jobs claimed safely.', 'built', []],
  ['Worker', 'The whole backend works from the command line.', 'built', ['Run end to end on a development machine with real articles']],
  ['HTTP API', 'POST /v1/resolve, jobs, admin, /audio/*.', 'built', []],
  ['Badge & player', 'A visitor on a real page hears the article.', 'built', ['Open: real browsers and phones, including iOS Safari', 'The badge that ships today is a plain button; the design on the badge page is next']],
  ['Feed & pre-warm', 'Podcast apps can subscribe; new posts ready before visits.', 'built', ["Open: Apple's and Spotify's validators, and a real podcast app"]],
];
const FAQ = [
  ['Does it send my articles to a cloud AI?', 'No. TTS runs on your machine; no telemetry.'],
  ['Do I need a GPU?', 'No. CPU-only is the baseline; a GPU endpoint is optional.'],
  ['What languages?', 'English only for now.'],
  ["Can visitors' browsers inject text?", 'No. The server fetches and extracts the page itself; the badge only sends the URL.'],
  ['What happens when I edit a post?', 'Only the changed paragraphs are re-synthesized; the feed GUID stays the same.'],
  ['Is it production-ready?', 'Not yet. See the roadmap.'],
  ['License?', 'Apache-2.0.'],
];

function accordion(container) {
  container.addEventListener('click', (e) => {
    const button = e.target.closest('button[aria-controls]');
    if (!button) return;
    const body = document.getElementById(button.getAttribute('aria-controls'));
    body.hidden = !body.hidden;
    button.setAttribute('aria-expanded', String(!body.hidden));
    button.querySelector('.sign').textContent = body.hidden ? '+' : '−';
  });
}

function roadmap() {
  const list = $('#pp-phases');
  list.innerHTML = PHASES.map(([name, outcome, status, notes], n) => {
    const open = status === 'progress';
    return `<li class="${status}">
      <button type="button" aria-expanded="${open}" aria-controls="pp-ph-${n}"><span class="n">${n}</span><span class="name">${name}</span><span class="leader" aria-hidden="true"></span><span class="status">${STATUS[status]}</span><span class="sign" aria-hidden="true">${open ? '−' : '+'}</span></button>
      <div class="body" id="pp-ph-${n}"${open ? '' : ' hidden'}><p>${outcome}</p>
        ${status === 'progress' ? '<div class="bar"><span role="img" aria-label="Most of Phase 1 is done"><i></i></span>Most of Phase 1 done</div>' : ''}
        ${notes.length ? `<ul>${notes.map((t) => `<li>${t}</li>`).join('')}</ul>` : ''}
      </div></li>`;
  }).join('');
  accordion(list);
}

function faq() {
  const list = $('#pp-faq');
  list.innerHTML = FAQ.map(([q, a], i) => `<div><h3><button type="button" id="pp-fq-b${i}" aria-expanded="false" aria-controls="pp-fq-p${i}">${q}<span class="sign" aria-hidden="true">+</span></button></h3><div id="pp-fq-p${i}" role="region" aria-labelledby="pp-fq-b${i}" hidden>${a}</div></div>`).join('');
  accordion(list);
}

hero();
ways();
mountPlayground($('#pp-playground'));
how();
voices();
terminal();
principles();
roadmap();
faq();
