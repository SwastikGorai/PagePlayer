import { form, h, helpTrigger } from './ui.js';
import { setting } from './settings.js';

// Qualitative only: the number input beside the slider is the one place the
// value itself is shown.
const paceLabel = (v) => {
  const n = Number(v);
  if (v === '' || !Number.isFinite(n)) return '';
  if (Math.abs(n - 1) < 0.005) return 'Normal pace';
  if (n < 0.6) return 'Much slower';
  if (n < 1) return 'A little slower';
  return n <= 1.5 ? 'A little faster' : 'Much faster';
};

const pretty = (s) => (s ? s[0].toUpperCase() + s.slice(1) : s);

export function voice(ctx) {
  const { site } = ctx;
  const engines = () => ctx.engines || [];
  let engine = site.engine;
  let picked = site.voice;
  let voiceSelect = null;
  let voiceHint = null;
  const summaryValue = h('span', { class: 'voice-summary-value' });
  let syncSpeed = () => {}; // assigned by the speed field's render; onDiscard re-syncs the segments

  const updateSummary = () => {
    const current = engines().find((e) => e.engine === engine);
    const count = current ? current.voices.length : 0;
    summaryValue.textContent =
      `${pretty(engine)} · ${picked || 'engine default'}${count ? ` · ${count} voice${count === 1 ? '' : 's'}` : ''}`;
  };

  const refill = (formEl) => {
    engine = formEl.elements.engine.value;
    picked = (voiceSelect || formEl.elements.voice).value; // judge from the control in front of the owner, not the saved value
    const current = engines().find((e) => e.engine === engine);
    if (!voiceSelect || !current || !current.voices.length) return;
    const options = ['', ...current.voices];
    picked = options.includes(picked) ? picked : '';
    voiceSelect.replaceChildren(...options.map((v) =>
      h('option', { value: v, text: v === '' ? 'Engine default' : v, selected: v === picked })));
    voiceSelect.value = picked;
    if (voiceHint) voiceHint.textContent = `${pretty(engine)} voices. Leave empty for the engine default.`;
    updateSummary();
    voiceSelect.dispatchEvent(new Event('input', { bubbles: true })); // the form becomes dirty
  };

  const voiceField = () => {
    const current = engines().find((e) => e.engine === engine);
    const hint = `${pretty(engine)} voices. Leave empty for the engine default.`;
    return current && current.voices.length
      ? setting('voice', { options: [['', 'Engine default'], ...current.voices], value: picked, hint,
        render: (input, message) => {
          voiceSelect = input;
          voiceHint = h('small', { text: hint });
          input.addEventListener('input', () => { picked = input.value; updateSummary(); });
          return h('label', { class: 'field' }, h('span', { text: 'Voice' }), input, voiceHint, message);
        } })
      : setting('voice', { value: picked });
  };

  const speed = setting('speed', {
    type: 'number', value: site.speed, min: 0.25, max: 4, step: 0.05,
    render: (input, message) => {
      // The segmented presets are the control; the number input stays in the
      // form (screen-reader only) as the value validation and saving read.
      input.classList.add('sr');
      input.setAttribute('aria-label', 'Speed');
      const caption = h('span', { class: 'speed-caption' });
      const values = [0.5, 1, 1.5, 2, 2.5, 3, 3.5, 4];
      const presets = values.map((v, i) => {
        const b = h('button', { type: 'button', class: 'speed-preset', text: `${v}×`, 'aria-pressed': 'false', 'aria-label': `Speed ${v} times` });
        b.addEventListener('click', () => {
          input.value = String(v);
          // A programmatic value change fires no event: announce it, so dirty tracking and validation run.
          input.dispatchEvent(new Event('input', { bubbles: true }));
        });
        b.addEventListener('keydown', (e) => {
          if (e.key !== 'ArrowRight' && e.key !== 'ArrowLeft') return;
          e.preventDefault();
          const j = (i + (e.key === 'ArrowRight' ? 1 : -1) + values.length) % values.length;
          presets[j].click();
          presets[j].focus();
        });
        return b;
      });
      const sync = () => {
        const n = Number(input.value);
        const hit = values.findIndex((v) => input.value !== '' && Number.isFinite(n) && Math.abs(n - v) < 1e-9);
        presets.forEach((b, i) => {
          b.setAttribute('aria-pressed', String(i === hit));
          b.tabIndex = i === (hit >= 0 ? hit : 0) ? 0 : -1; // roving tabindex: the group is one tab stop, arrows move within it
        });
        caption.textContent = input.value === '' || !Number.isFinite(n) ? ''
          : hit >= 0 ? paceLabel(input.value) : `Custom speed ${input.value}× · ${paceLabel(input.value)}`;
      };
      syncSpeed = sync;
      input.addEventListener('input', sync);
      sync();
      return h('div', { class: 'field' }, h('span', { text: 'Speed' }, helpTrigger('speed', 'Speed')),
        input,
        h('div', { class: 'speed-presets', role: 'group', 'aria-label': 'Speed presets' }, presets),
        caption, message);
    },
  });

  const engineOptions = () => [...new Set([site.engine, ...engines().map((e) => e.engine)])].map((id) => {
    const e = engines().find((x) => x.engine === id);
    const count = e ? e.voices.length : 0;
    const label = `${pretty(id)}${count ? ` · ${count} voice${count === 1 ? '' : 's'}` : ''}${e && e.ready === false ? ' · unavailable' : ''}`;
    return [id, label];
  });

  const el = form([
    engines().length
      ? setting('engine', { options: engineOptions(), value: site.engine })
      : setting('engine', { value: site.engine, required: true }),
    voiceField(),
    speed,
  ], { save: true, discard: 'Discard', onDiscard: () => syncSpeed(), onSubmit: async (v) => { await ctx.save(v); ctx.announce('Saved'); } });
  el.elements.engine.addEventListener('change', () => refill(el));
  updateSummary();
  return h('div', { class: 'view' },
    h('p', { class: 'lede', text: 'Changing the engine, voice or speed makes new audio for every article as it is next requested. That counts toward the character quota.' }),
    h('div', { class: 'voice-summary' }, h('span', { class: 'voice-summary-label', text: 'Narrator' }), summaryValue),
    el);
}
