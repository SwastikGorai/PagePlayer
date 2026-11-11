import { mss } from './site.js';
import { createBadge } from './ppbadge.js';

const $ = (id) => document.getElementById(id);
const DURATION = 240;

/* try it */
const live = { state: 'idle', filled: 24, t: 0 };
let timer;
const tryBadge = createBadge($('pp-try'), { onToggle: toggle, onSeek: seek });

function render() {
  const on = live.state === 'playing' || live.state === 'paused';
  tryBadge.set({
    state: live.state, filled: Math.floor(live.filled), playhead: on ? Math.min(23, Math.floor((live.t / DURATION) * 24)) : -1,
    elapsed: mss(live.t), remaining: mss(DURATION - live.t),
  });
}

function play() {
  live.state = 'playing';
  clearInterval(timer);
  timer = setInterval(() => {
    if (live.state !== 'playing') return;
    live.t += 0.25;
    live.filled = Math.min(24, live.filled + 0.1);
    if (live.t >= DURATION) {
      clearInterval(timer);
      Object.assign(live, { state: 'idle', t: 0, filled: 24 });
    }
    render();
  }, 250);
  render();
}

function toggle() {
  clearInterval(timer);
  if (live.state === 'idle') {
    Object.assign(live, { state: 'preparing', filled: 0, t: 0 });
    timer = setInterval(() => {
      live.filled += 2;
      if (live.filled >= 6) play();
      else render();
    }, 250);
  } else if (live.state === 'playing') live.state = 'paused';
  else if (live.state === 'paused') return play();
  else Object.assign(live, { state: 'idle', filled: 24 });
  render();
}

function seek(delta) {
  if (live.state !== 'playing' && live.state !== 'paused') return;
  live.t = Math.min(Math.max(0, live.t + delta), DURATION - 1);
  render();
}

/* states matrix */
const STATES = [
  { state: 'idle', desc: 'Ready to play. Duration shown; waveform muted.', aria: 'button "Play article audio"' },
  { state: 'preparing', desc: 'Blocks fill one by one as chunks are synthesized. Chunk 0 first.', aria: 'aria-live: "Preparing audio"', filled: 9 },
  { state: 'playing', desc: 'Red block is the playhead. Played blocks ink; ready blocks muted; pending blocks grey.', aria: 'button "Pause article audio" · live: "Playing"', filled: 18, playhead: 8, elapsed: '1:24', remaining: '2:36' },
  { state: 'paused', desc: 'Playhead holds its place.', aria: 'button "Play article audio" · live: "Paused"', playhead: 8, elapsed: '1:24', remaining: '2:36' },
  { state: 'buffering', desc: 'The playhead caught up with synthesis. The current block blinks.', aria: 'live: "Buffering"', filled: 12, playhead: 12, elapsed: '2:00' },
  { state: 'error', desc: 'Muted and inert. Never a broken UI on the host page.', aria: 'aria-disabled="true" · live: "Audio unavailable"' },
  { state: 'background', desc: 'Long article queued behind pre-warm work, or a slower engine. Clock glyph.', aria: 'live: "Audio ready in about 3 minutes"' },
];
const matrix = [];
const focus = $('pp-focus');

STATES.forEach(({ desc, aria, ...props }) => {
  const row = document.createElement('div');
  row.className = 'state-row';
  row.innerHTML = `<div><p class="name">${props.state}</p><p class="desc">${desc}</p><p class="aria">${aria.replace(/"/g, '&quot;')}</p></div>
    <div class="cells">${['day', 'night'].map((theme) => `<div class="cell" data-theme="${theme}"><span>${theme}</span><div><span></span><span class="touch"></span></div></div>`).join('')}</div>`;
  row.querySelectorAll('.cell > div > span').forEach((host) => {
    const touch = host.classList.contains('touch');
    matrix.push(createBadge(host, { remaining: '4:00', ...props, size: touch ? 'touch' : 'desktop', showVoice: !touch, forceFocus: focus.checked }));
  });
  $('pp-states').append(row);
});
focus.addEventListener('change', () => matrix.forEach((b) => b.set({ forceFocus: focus.checked })));

/* reference tables */
const rows = (pairs, render) => pairs.map(render).join('');

$('pp-anatomy').innerHTML = rows([
  ['Height, desktop / touch', '40 / 44 px'], ['Play button diameter', '32 / 36 px'], ['Padding left / right', '4 / 14 px'],
  ['Gap between parts', '10 px'], ['Border', '1 px var(--border)'], ['Radius', '999 px'],
  ['Label', 'Geist 600 13 px'], ['Time / duration', 'Geist Mono 11.5 px'], ['Voice label', 'Geist Mono 11 px, 1 px rule left'],
  ['Waveform', '24 blocks · 3 px wide · 2 px gap'], ['Block heights', '7–18 px (touch ×1.1)'], ['Focus ring', '2 px var(--focus), offset 2 px'],
  ['Size budget', '< 25 KB gzipped (today: about 3 KB)'], ['Loading', 'async, never blocks host page'],
], ([k, v]) => `<div><span>${k}</span><span>${v}</span></div>`);

$('pp-a11y').innerHTML = rows([
  ['Space / Enter', 'Toggle play and pause (native button).'], ['← / →', 'Seek back or forward 10 s while playing or paused.'],
  ['Tab', 'One tab stop: the play button.'], ['role="group"', 'Wrapper, labelled "Article audio, PagePlayer".'],
  ['aria-label', '"Play article audio" / "Pause article audio" / "Cancel preparing audio".'],
  ['aria-live="polite"', 'Announces state changes: Preparing audio, Playing, Paused, Buffering, Audio unavailable.'],
  ['aria-disabled', '"true" in error and background states.'], ['Waveform', 'aria-hidden; the time text carries the information.'],
], ([k, v]) => `<div><code>${k}</code><span>${v}</span></div>`);

$('pp-colors').innerHTML = rows([
  ['paper', '#F5F1E8', '#121110', 'page'], ['paper-2', '#EDE7DA', '#1A1917', 'panels'], ['paper-3', '#E3DBC9', '#25231F', 'shadows, chips'],
  ['surface', '#FBF8F2', '#1D1B19', 'badge fill'], ['ink', '#1B1A17', '#EDE6D8', 'text, synthesized'], ['ink-2', '#47433B', '#C3BBAC', 'secondary text'],
  ['ink-3', '#676155', '#9D9688', 'muted, ready'], ['rule', '#CDC4B1', '#36332D', 'hairlines'], ['pending', '#CEC6B5', '#3D3A34', 'pending blocks'],
  ['accent', '#E8462A', '#E8462A', 'on-air, playhead'], ['accent-ink', '#B3321B', '#FF7A5E', 'accent as text'], ['teal', '#2B726C', '#63B8AE', 'cached, reused'],
  ['teal-wash', '#D8E7E2', '#15302C', 'reused fill'], ['hl', '#ECDDB8', '#2D231D', 'read-along'], ['focus', '#B3321B', '#FF7A5E', 'focus ring'],
  ['term-bg', '#141311', '#0B0A09', 'terminal'],
], ([name, day, night, use]) => `<div><span class="pair"><i data-theme="day" style="background:var(--${name})"></i><i data-theme="night" style="background:var(--${name})"></i></span><span class="txt"><code>--${name}</code><small>${day} / ${night} · ${use}</small></span></div>`);

$('pp-spacing').innerHTML = rows([4, 8, 12, 16, 24, 32, 48, 72], (n) => `<div><span>${n}</span><i style="width:${n * 3}px"></i></div>`);

render();
