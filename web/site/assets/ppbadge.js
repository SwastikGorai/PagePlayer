const HEIGHTS = [8, 12, 16, 10, 18, 14, 9, 13, 17, 11, 7, 15, 18, 12, 10, 16, 8, 14, 11, 17, 9, 13, 15, 10];

const DEFAULTS = {
  state: 'idle', size: 'desktop', filled: 24, playhead: -1, duration: '4 min', elapsed: '0:00',
  remaining: '0:00', voice: 'Kokoro · af_heart', showVoice: true, forceFocus: false,
};

export function createBadge(host, initial = {}) {
  let props = { ...DEFAULTS, ...initial };
  host.innerHTML = `<div class="ppb" role="group" aria-label="Article audio player">
    <button type="button" class="ppb-btn"><span class="ppb-g g-play"></span><span class="ppb-g g-pause"><i></i><i></i></span><span class="ppb-g g-spin"></span><span class="ppb-g g-clock"></span><span class="ppb-g g-err"></span></button>
    <span class="ppb-text"><span class="ppb-label"></span><span class="ppb-meta"></span></span>
    <span class="ppb-wave" aria-hidden="true">${HEIGHTS.map(() => '<span></span>').join('')}</span>
    <span class="ppb-voice"></span>
    <span class="sr" aria-live="polite"></span>
  </div>`;
  const el = host.firstElementChild;
  const button = el.querySelector('button');
  const [label, meta] = el.querySelector('.ppb-text').children;
  const wave = [...el.querySelector('.ppb-wave').children];
  const voice = el.querySelector('.ppb-voice');
  const live = el.querySelector('[aria-live]');
  const inert = () => props.state === 'background';

  button.addEventListener('click', () => !inert() && props.onToggle?.());
  button.addEventListener('keydown', (e) => {
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
    e.preventDefault();
    props.onSeek?.(e.key === 'ArrowLeft' ? -10 : 10);
  });

  function render() {
    const p = props;
    const s = p.state;
    const times = `${p.elapsed} / −${p.remaining}`;
    const text = {
      idle: ['Listen', '· ' + p.duration, ''],
      preparing: ['Preparing audio…', '', 'Preparing audio'],
      playing: ['Playing', times, 'Playing'],
      paused: ['Paused', times, 'Paused'],
      buffering: ['Buffering…', p.elapsed, 'Buffering'],
      error: ['Audio not available', '', 'Audio not available'],
      background: ['Audio ready in a few minutes', '', 'Audio ready in a few minutes'],
    }[s];
    el.dataset.state = s;
    el.classList.toggle('touch', p.size === 'touch');
    el.classList.toggle('focus', p.forceFocus);
    label.textContent = text[0];
    meta.textContent = text[1];
    if (live.textContent !== text[2]) live.textContent = text[2];
    voice.textContent = p.voice;
    voice.hidden = !p.showVoice;
    button.setAttribute('aria-busy', String(s === 'preparing' || s === 'buffering'));
    button.setAttribute('aria-label', s === 'playing' || s === 'buffering' ? 'Pause article audio'
      : s === 'preparing' ? 'Preparing the article audio' : s === 'background' ? 'The audio is being prepared'
      : s === 'error' ? 'Try loading the article audio again' : s === 'idle' ? 'Listen to this article' : 'Play article audio');
    wave.forEach((b, i) => {
      let color = 'var(--ink-3)';
      if (s === 'preparing') color = i < p.filled ? 'var(--ink)' : 'var(--pending)';
      else if (s === 'playing' || s === 'paused' || s === 'buffering') {
        color = i < p.playhead ? 'var(--ink)' : i === p.playhead ? 'var(--accent)' : i < p.filled ? 'var(--ink-3)' : 'var(--pending)';
      } else if (s === 'error' || s === 'background') color = 'var(--pending)';
      b.style.height = HEIGHTS[i] + 'px';
      b.style.background = color;
      b.style.animation = s === 'buffering' && i === p.playhead ? 'pp-blink 1s ease-in-out infinite' : '';
    });
  }

  render();
  return { set(next) { props = { ...props, ...next }; render(); } };
}
