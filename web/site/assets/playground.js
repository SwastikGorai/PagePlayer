const SAMPLE = [
  'Press play on an article and PagePlayer starts with one short sentence. That first sentence is its own chunk, so audio can begin within seconds while the rest of the piece is still being made. The worker keeps going in the background, paragraph by paragraph, and the player picks up each new chunk as it lands.',
  'The badge sends only two things: a site key and a URL. The server fetches the page itself. It blocks private, loopback and metadata addresses, and checks again on every redirect. Then it pulls the article out of the page and leaves the navigation, the comments and the cookie banner behind. If the page is not an article, nothing goes to the TTS model at all.',
  'Next, the text is split into paragraphs, and each paragraph into chunks sized for the voice engine, about three hundred characters in this demo. A chunk never crosses a paragraph boundary. Every chunk gets a key: a hash of its text plus the voice profile. Same words, same voice, same key. Dr. Kokoro is not a real doctor, and the U.S. spelling in this sentence does not confuse the splitter.',
  'Before anything is synthesized, the worker looks each key up. If audio for that key already exists, it is reused as it is and nothing goes to the model. A second request for an unchanged article therefore makes zero TTS calls, however many people press play. The cost of a popular post is the cost of reading it once.',
  "Try it here. Change a word in this paragraph and watch the map. Only this paragraph's chunks turn grey and get made again, because their text changed. Every other chunk keeps its key, so it stays teal and comes from the cache.",
  'When the chunks are ready, they are joined into one MP3 for this revision. The file goes to the blob store once and is served from a URL that never changes. The badge plays it, and the podcast feed lists it as an episode, labelled AI-narrated.',
];
const VOICES = ['af_heart', 'am_michael'];
const MAX_CHARS = 300;
const STATUS_TEXT = { pending: 'queued', spin: 'tts…', ink: 'new', reused: 'reused' };
const CALLS_LABEL = { first: 'TTS calls (first visit):', edit: 'TTS calls this edit:', voice: 'TTS calls (new voice):', revisit: 'TTS calls:' };

export function fnv(s) {
  let h = 0x811c9dc5;
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return (h >>> 0).toString(16).padStart(8, '0');
}

export function sentences(p) {
  const guarded = p.replace(/\b(Dr|Mr|Mrs|Ms|St|Jr|Prof|vs|etc|e\.g|i\.e|U\.S|U\.K)\./g, (m) => m.replace(/\./g, '\u0001'));
  return guarded.split(/(?<=[.!?][”"’)]?)\s+(?=[“"(]?[A-Z0-9])/).map((x) => x.replace(/\u0001/g, '.').trim()).filter(Boolean);
}

export function chunkify(texts) {
  const paras = texts.join('\n\n').split(/\n\s*\n/).map((s) => s.replace(/\s+/g, ' ').trim()).filter(Boolean);
  return paras.map((p, pi) => {
    const ss = sentences(p);
    const out = [];
    let cur = '';
    let i = 0;
    if (pi === 0 && ss.length) { out.push(ss[0]); i = 1; }
    for (; i < ss.length; i++) {
      if (cur && (cur + ' ' + ss[i]).length > MAX_CHARS) { out.push(cur); cur = ss[i]; } else cur = cur ? cur + ' ' + ss[i] : ss[i];
    }
    if (cur) out.push(cur);
    return out;
  });
}

export function mountPlayground(host) {
  host.innerHTML = `<div class="pg">
    <div class="pg-cols">
      <div class="pg-left">
        <div class="pg-head"><span>Sample article · click any paragraph to edit</span>
          <div class="pg-voices" role="radiogroup" aria-label="Voice profile">${VOICES.map((v) => `<button type="button" role="radio" data-voice="${v}">${v}</button>`).join('')}</div>
        </div>
        ${SAMPLE.map((_, i) => `<div class="pg-para"><label for="pp-para-${i}">¶${i + 1}</label><textarea id="pp-para-${i}" rows="3" spellcheck="false"></textarea></div>`).join('')}
      </div>
      <div class="pg-map panel">
        <div class="pg-map-head"><h3>Segment map</h3>
          <div class="legend"><span><i></i>pending</span><span><i class="ink"></i>synthesized</span><span><i class="reused"></i>reused</span></div>
        </div>
        <div class="pg-rows" aria-hidden="true"></div>
        <div class="pg-count" role="status" aria-live="polite"></div>
        <div class="pg-btns"><button type="button" class="pg-revisit">Revisit unchanged article</button><button type="button" class="pg-reset">Reset sample</button></div>
      </div>
    </div>
    <p class="pg-caption"><strong>The rule.</strong> Chunks are keyed by <code class="code-chip">hash(chunk text) + voice profile</code>, and a paragraph's chunks depend only on that paragraph, so edits stay local. The small first chunk is a fixed split of paragraph 1's first sentence, so editing later paragraphs never moves it. Hashes here are FNV-1a, computed in your browser; the server uses SHA-256.</p>
  </div>`;

  const areas = [...host.querySelectorAll('textarea')];
  const voiceBtns = [...host.querySelectorAll('[data-voice]')];
  const rowsEl = host.querySelector('.pg-rows');
  const countEl = host.querySelector('.pg-count');
  const map = host.querySelector('.pg-map');
  const cache = new Set();
  let voice = VOICES[0];
  let chunks = [];
  let mode = 'first';
  let calls = 0;
  let gen = 0;
  let timers = [];
  let debounce;

  const later = (fn, ms) => timers.push(setTimeout(fn, ms));

  function count() {
    const pending = chunks.filter((c) => c.status === 'pending' || c.status === 'spin').length;
    const reused = chunks.length - calls;
    const note = pending > 0 ? `synthesizing… ${calls - pending}/${calls}` : mode === 'first' ? 'nothing was cached yet' : mode === 'revisit' ? 'unchanged article, served from cache' : '';
    countEl.innerHTML = `<span>${CALLS_LABEL[mode]} <strong>${calls}</strong></span><span class="teal">Reused: <strong>${reused}</strong> ${reused === 1 ? 'segment' : 'segments'}</span><span class="note">${note}</span>`;
  }

  function paint(c) {
    c.el.className = 'chunk ' + c.status;
    c.el.lastElementChild.textContent = `${voice} · ${c.first ? 'chunk 0' : STATUS_TEXT[c.status]}`;
    c.el.style.animation = c.status === 'reused' ? `pp-pulse-${gen % 2 ? 'a' : 'b'} 1.1s ease-out` : '';
  }

  function compute(nextMode) {
    timers.forEach(clearTimeout);
    timers = [];
    mode = nextMode;
    gen++;
    map.querySelector('.stamp')?.remove();
    voiceBtns.forEach((b) => b.setAttribute('aria-checked', String(b.dataset.voice === voice)));
    chunks = [];
    rowsEl.innerHTML = '';
    chunkify(areas.map((a) => a.value)).forEach((texts, pi) => {
      const row = document.createElement('div');
      row.className = 'pg-row';
      row.innerHTML = `<span>¶${pi + 1}</span><div></div>`;
      texts.forEach((text, ci) => {
        const key = fnv(voice + '|' + text);
        const hit = mode === 'revisit' || cache.has(key);
        cache.add(key);
        const el = document.createElement('div');
        el.style.flex = `${Math.max(1, Math.round(text.length / 60))} 1 74px`;
        el.innerHTML = `<b>${key.slice(0, 4)}…</b><small></small>`;
        row.lastElementChild.append(el);
        const c = { el, status: hit ? 'reused' : 'pending', first: pi === 0 && ci === 0 };
        chunks.push(c);
        paint(c);
      });
      rowsEl.append(row);
    });
    const fresh = chunks.filter((c) => c.status === 'pending');
    calls = fresh.length;
    const set = (c, status) => { c.status = status; paint(c); count(); };
    fresh.forEach((c, k) => {
      if (matchMedia('(prefers-reduced-motion: reduce)').matches) return set(c, 'ink');
      later(() => set(c, 'spin'), 180 + k * 60);
      later(() => set(c, 'ink'), 650 + k * 380);
    });
    if (mode === 'revisit') {
      map.insertAdjacentHTML('beforeend', '<div class="stamp" aria-hidden="true">CACHED<span>TTS CALLS: 0</span></div>');
    }
    count();
  }

  function reset() {
    areas.forEach((a, i) => { a.value = SAMPLE[i]; });
  }

  areas.forEach((a) => a.addEventListener('input', () => {
    clearTimeout(debounce);
    debounce = setTimeout(() => compute('edit'), 550);
  }));
  voiceBtns.forEach((b) => b.addEventListener('click', () => {
    if (b.dataset.voice === voice) return;
    voice = b.dataset.voice;
    compute('voice');
  }));
  host.querySelector('.pg-revisit').addEventListener('click', () => compute('revisit'));
  host.querySelector('.pg-reset').addEventListener('click', () => { reset(); compute('edit'); });

  reset();
  compute('first');
}
