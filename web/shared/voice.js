import { form, h, helpTrigger } from './ui.js';
import { setting } from './settings.js';

const paceLabel = (v) => {
  const n = Number(v);
  if (v === '' || !Number.isFinite(n) || Math.abs(n - 1) < 0.005) return 'Normal pace';
  return `${n.toFixed(2).replace(/\.?0+$/, '')}× ${n < 1 ? 'slower' : 'faster'}`;
};

export function voice(ctx) {
  const { site } = ctx;
  const engines = () => ctx.engines || [];
  let engine = site.engine;
  let picked = site.voice;
  let voiceSelect = null;
  let voiceHint = null;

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
    if (voiceHint) voiceHint.textContent = `Voices of ${engine}. Leave empty for the engine default.`;
    voiceSelect.dispatchEvent(new Event('input', { bubbles: true })); // the form becomes dirty
  };

  const voiceField = () => {
    const current = engines().find((e) => e.engine === engine);
    const hint = `Voices of ${engine}. Leave empty for the engine default.`;
    return current && current.voices.length
      ? setting('voice', { options: [['', 'Engine default'], ...current.voices], value: picked, hint,
        render: (input, message) => {
          voiceSelect = input;
          voiceHint = h('small', { text: hint });
          return h('label', { class: 'field' }, h('span', { text: 'Voice' }), input, voiceHint, message);
        } })
      : setting('voice', { value: picked });
  };

  const speed = setting('speed', {
    type: 'number', value: site.speed, min: 0.25, max: 4, step: 0.05,
    render: (input, message) => {
      input.setAttribute('aria-label', 'Speed');
      const pace = h('span', { class: 'speed-pace', text: paceLabel(input.value) });
      const slider = h('input', { type: 'range', min: 0.25, max: 4, step: 0.05, value: input.value, 'aria-label': 'Speed, slider' });
      slider.addEventListener('input', () => {
        input.value = slider.value;
        // a programmatic value change fires no event: announce it, so dirty tracking and validation run.
        // Safe from loops: the number's own listener writes slider.value, a property write that fires nothing.
        input.dispatchEvent(new Event('input', { bubbles: true }));
      });
      input.addEventListener('input', () => {
        const n = Number(input.value);
        if (input.value !== '' && n >= 0.25 && n <= 4) slider.value = String(n);
        pace.textContent = paceLabel(input.value);
      });
      return h('div', { class: 'field' }, h('span', { text: 'Speed' }, helpTrigger('speed', 'Speed')), h('div', { class: 'speed-row' }, slider, input), pace, message);
    },
  });

  const el = form([
    engines().length
      ? setting('engine', { options: [...new Set([site.engine, ...engines().map((e) => e.engine)])], value: site.engine })
      : setting('engine', { value: site.engine, required: true }),
    voiceField(),
    speed,
  ], { save: true, onSubmit: async (v) => { await ctx.save(v); ctx.announce('Saved'); } });
  el.elements.engine.addEventListener('change', () => refill(el));
  return h('div', { class: 'view' },
    h('p', { class: 'lede', text: 'Changing the engine, voice or speed makes new audio for every article as it is next requested. That counts toward the character quota.' }),
    el);
}
