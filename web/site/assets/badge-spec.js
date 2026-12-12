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
  Object.assign(live, { state: 'playing', filled: 24 });
  clearInterval(timer);
  timer = setInterval(() => {
    if (live.state !== 'playing') return;
    live.t += 0.25;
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
    timer = setTimeout(play, 750);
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
  { state: 'idle', desc: 'Ready to play. The length shows when the article already has audio; the voice always shows.', aria: 'button "Listen to this article"' },
  { state: 'preparing', desc: 'The first click asks the server for the audio. Blocks fill in as parts are made.', aria: 'aria-busy="true" · status: "Preparing audio…"', filled: 0 },
  { state: 'playing', desc: 'The red block is the playhead. Blocks before it are solid, blocks after it are muted.', aria: 'button "Pause article audio" · status: "Playing"', playhead: 8, elapsed: '1:24', remaining: '2:36' },
  { state: 'paused', desc: 'The playhead holds its place.', aria: 'button "Play article audio" · status: "Paused"', playhead: 8, elapsed: '1:24', remaining: '2:36' },
  { state: 'buffering', desc: 'The listener caught up with synthesis. Playback goes on by itself when the next part is stored.', aria: 'aria-busy="true" · status: "Buffering…"', playhead: 12, elapsed: '2:00' },
  { state: 'error', desc: 'Muted. A click tries again. The host page is never broken.', aria: 'button "Try loading the article audio again" · status: "Audio not available"' },
  { state: 'background', desc: 'A slower engine makes the whole file first. The badge offers it when it is ready. In data-state this is "waiting".', aria: 'status: "Audio ready in a few minutes"' },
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
  ['Gap between parts', '10 px'], ['Border', '1 px var(--border)'], ['Fill', 'var(--surface)'], ['Radius', '999 px'],
  ['Label', 'System sans-serif, 600, 13 px'], ['Time / duration', 'System monospace 11.5 px'], ['Voice label', 'System monospace 11 px, 1 px rule left'],
  ['Waveform', '24 blocks · 3 px wide · 2 px gap'], ['Block heights', '7–18 px'], ['Focus ring', '2 px var(--focus), offset 2 px'], ['Accent', '--pageplayer-accent, default #E8462A'],
  ['Size', 'About 6 KB gzipped'], ['Loading', 'async, never blocks host page'],
], ([k, v]) => `<div><span>${k}</span><span>${v}</span></div>`);

$('pp-a11y').innerHTML = rows([
  ['Space / Enter', 'Toggle play and pause (native button).'], ['← / →', 'Skip back or forward 10 s once the finished file is playing.'],
  ['Tab', 'One tab stop: the play button.'], ['role="group"', 'Wrapper, labelled "Article audio player".'],
  ['aria-label', '"Listen to this article" / "Pause article audio" / "Play article audio" / "Try loading the article audio again".'],
  ['role="status"', 'The label is a polite live region: Preparing audio…, Playing, Paused, Buffering…, Audio not available.'],
  ['aria-busy', '"true" while preparing and buffering.'], ['Waveform', 'aria-hidden; the time text carries the information.'],
], ([k, v]) => `<div><code>${k}</code><span>${v}</span></div>`);

$('pp-colors').innerHTML = rows([
  ['paper', '#F5F1E8', '#121110', 'page'], ['paper-2', '#EDE7DA', '#1A1917', 'panels'], ['paper-3', '#E3DBC9', '#25231F', 'shadows, chips'],
  ['surface', '#FBF8F2', '#1D1B19', 'badge fill'], ['ink', '#1B1A17', '#EDE6D8', 'text, synthesized'], ['ink-2', '#47433B', '#C3BBAC', 'secondary text'],
  ['ink-3', '#676155', '#9D9688', 'muted, ready'], ['rule', '#CDC4B1', '#36332D', 'hairlines'], ['pending', '#CEC6B5', '#3D3A34', 'pending blocks'],
  ['accent', '#E8462A', '#E8462A', 'on-air, playhead'], ['accent-ink', '#B3321B', '#FF7A5E', 'accent as text'], ['teal', '#2B726C', '#63B8AE', 'cached, reused'],
  ['teal-wash', '#D8E7E2', '#15302C', 'reused fill'], ['hl', '#ECDDB8', '#2D231D', 'read-along'], ['focus', '#B3321B', '#FF7A5E', 'focus ring'],
  ['term-bg', '#141311', '#0B0A09', 'terminal'],
], ([name, day, night, use]) => `<div><span class="pair"><i data-theme="day" style="background:var(--${name})"></i><i data-theme="night" style="background:var(--${name})"></i></span><span class="txt"><code>--${name}</code><small>${day} / ${night} · ${use}</small></span></div>`);

$('pp-spacing').innerHTML = rows([2, 4, 8, 12, 16, 20, 24, 32, 40, 48, 64, 80, 96, 128], (n) => `<div><span>${n}</span><i style="width:${n * 2}px"></i></div>`);

render();
