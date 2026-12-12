import { drawCheck, flash, reduced } from './motion.js';
import { SETTINGS } from './settings.js';

export function client({ token, onUnauthorized = () => {}, fetchFn } = {}) {
  return async function api(method, path, body) {
    const headers = {};
    const raw = body instanceof Blob;
    if (body !== undefined) headers['Content-Type'] = raw ? body.type : 'application/json';
    const bearer = token && token();
    if (bearer) headers.Authorization = `Bearer ${bearer}`;
    const res = await (fetchFn || fetch)(path, {
      method, headers, credentials: 'same-origin', body: body === undefined || raw ? body : JSON.stringify(body),
    });
    const data = await res.json().catch(() => ({}));
    if (res.ok) return data;
    if (res.status === 401) onUnauthorized();
    throw Object.assign(new Error(data.error || res.statusText || `error ${res.status}`), { status: res.status });
  };
}

export const num = (n) => Number(n).toLocaleString('en-US');
export const size = (bytes) => {
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  const i = Math.min(units.length - 1, Math.floor(Math.log(Math.max(1, bytes)) / Math.log(1024)));
  return `${(bytes / 1024 ** i).toFixed(i ? 1 : 0)} ${units[i]}`;
};
export const cap = (n) => (Number(n) === 0 ? 'unlimited' : num(n));
export const when = (iso) => (iso ? new Date(iso).toLocaleString() : '');
export const lines = (text) => String(text).split(/[\n,]/).map((s) => s.trim()).filter(Boolean);
export const minutes = (words, speed = 1) => Math.max(1, Math.round(words / (160 * speed)));
// Server errors arrive as lowercase fragments; capitalise the first word only
// when it is plain lowercase letters, so identifiers and hosts stay untouched.
export const sentence = (text) => String(text ?? '').replace(/^[a-z]+(?=\s)/, (word) => word[0].toUpperCase() + word.slice(1));

export function route(hash) {
  return String(hash || '').replace(/^#\/?/, '').split('/').filter(Boolean).map(decodeURIComponent);
}

export function snippet(origin, siteKey) {
  return `<script async src="${origin}/badge.js" data-site-key="${siteKey}"></script>`;
}

export function h(tag, props, ...children) {
  const el = document.createElement(tag);
  for (const [key, value] of Object.entries(props || {})) {
    if (value == null || value === false) continue;
    if (key.startsWith('on')) el.addEventListener(key.slice(2), value);
    else if (key === 'class') el.className = value;
    else if (key === 'text') el.textContent = value;
    else if (key in el && !['list', 'form', 'type'].includes(key)) el[key] = value;
    else el.setAttribute(key, value === true ? '' : value);
  }
  el.append(...children.flat(Infinity).filter((c) => c != null && c !== false));
  return el;
}

export function chip(text, kind) {
  return h('span', { class: `chip ${kind || ''}`, text });
}

export function table(headers, rows, empty) {
  if (!rows.length) return h('p', { class: 'muted', text: empty || 'Nothing here yet.' });
  return h('div', { class: 'table-wrap' }, h('table', null,
    h('thead', null, h('tr', null, headers.map((text) => h('th', { scope: 'col', text })))),
    h('tbody', null, rows.map((cells) => h('tr', null, cells.map((cell) => h('td', null, cell)))))));
}

export function card(label, value, ...extra) {
  return h('div', { class: 'card' }, h('div', { class: 'label', text: label }), h('div', { class: 'value', text: value }), extra);
}

// In-page section nav for the account shell. Buttons scroll instead of
// linking: href="#section" would fight the hash router (#/billing etc.).
export function sectionNav(items) {
  const buttons = [];
  const nav = h('nav', { class: 'account-nav', 'aria-label': 'Page sections' }, items.map(([id, label]) => {
    const button = h('button', {
      type: 'button', class: 'account-nav-btn', text: label,
      onclick: () => {
        for (const b of buttons) b.removeAttribute('aria-current');
        button.setAttribute('aria-current', 'true');
        document.getElementById?.(id)?.scrollIntoView?.();
      },
    });
    buttons.push(button);
    return button;
  }));
  buttons[0]?.setAttribute('aria-current', 'true');
  return nav;
}

export function codeblock(text) {
  const copied = h('span', { role: 'status' });
  const copy = h('button', {
    class: 'btn quiet slim', type: 'button', text: 'Copy',
    onclick: async () => {
      try {
        await navigator.clipboard.writeText(text);
        copied.textContent = 'Copied';
      } catch (err) {
        copied.textContent = 'Select the text and copy it';
      }
    },
  });
  return h('div', null, h('pre', { class: 'codeblock', tabIndex: 0, text }), h('div', { class: 'row' }, copy, copied));
}

function revealable(input) {
  const toggle = h('button', { type: 'button', class: 'pw-toggle', text: 'Show', 'aria-pressed': 'false', 'aria-controls': input.id, 'aria-label': 'Show password' });
  toggle.addEventListener('click', () => {
    const show = input.type === 'password';
    input.type = show ? 'text' : 'password';
    toggle.textContent = show ? 'Hide' : 'Show';
    toggle.setAttribute('aria-pressed', String(show));
    toggle.setAttribute('aria-label', show ? 'Hide password' : 'Show password');
  });
  return h('span', { class: 'pw' }, input, toggle);
}

function control(f) {
  const base = { name: f.name, id: `f-${f.name}`, required: f.required, disabled: f.disabled };
  if (f.options) {
    const option = (o) => {
      const [value, label] = Array.isArray(o) ? o : [o, o];
      return h('option', { value, text: label, selected: String(value) === String(f.value ?? '') });
    };
    return h('select', base, f.options.map((o) => (o && o.group ? h('optgroup', { label: o.group }, o.options.map(option)) : option(o))));
  }
  if (f.type === 'lines') return h('textarea', { ...base, value: (f.value || []).join('\n') });
  if (f.multiline) return h('textarea', { ...base, maxLength: f.maxLength, value: f.value ?? '' });
  if (f.type === 'checkbox') return h('input', { ...base, type: 'checkbox', checked: Boolean(f.value) });
  return h('input', {
    ...base, type: f.type || 'text', value: f.value ?? '', pattern: f.pattern, minLength: f.minLength,
    maxLength: f.maxLength, min: f.min, max: f.max, step: f.step, autocomplete: f.autocomplete, placeholder: f.placeholder,
  });
}

export function values(form, fields) {
  const out = {};
  for (const f of fields) {
    const el = form.elements[f.name];
    if (f.type === 'checkbox') out[f.name] = el.checked;
    else if (f.type === 'lines') out[f.name] = lines(el.value);
    else if (f.type === 'number') out[f.name] = Number(el.value || 0);
    else out[f.name] = el.value.trim();
  }
  return out;
}

function crossfade(button, content, ms = 140) {
  const now = typeof content === 'string' ? h('span', { text: content }) : content;
  if (reduced()) return button.replaceChildren(now);
  const stage = h('span', { class: 'label-swap' }, h('span', { text: button.textContent }), now);
  button.replaceChildren(stage);
  const [old] = stage.children;
  old.animate({ opacity: [1, 0] }, { duration: ms, fill: 'forwards' });
  now.animate({ opacity: [0, 1] }, { duration: ms, fill: 'forwards' }).finished.catch(() => {})
    .then(() => { if (stage.isConnected) button.replaceChildren(now); });
}

function checkSvg() {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  svg.setAttribute('viewBox', '0 0 16 16');
  svg.setAttribute('class', 'check');
  svg.setAttribute('aria-hidden', 'true');
  const path = document.createElementNS('http://www.w3.org/2000/svg', 'path');
  path.setAttribute('d', 'M3.5 8.5 7 12l6-8');
  path.setAttribute('pathLength', '1');
  path.setAttribute('fill', 'none');
  path.setAttribute('stroke', 'currentColor');
  path.setAttribute('stroke-width', '2');
  path.setAttribute('stroke-linecap', 'round');
  path.setAttribute('stroke-linejoin', 'round');
  svg.append(path);
  return svg;
}

let docsFor = () => null;
export function docsLinks(fn) {
  docsFor = fn || (() => null);
}

let openHelp = null; // the one open card's hide(), so opening a second closes the first

// Field help: an icon that previews the setting on hover and links to its Docs
// entry. Icon paths are Lucide 0.460.0 circle-help (ISC licence). Everything is
// local to the wrapper, so a removed view takes its listeners and timers along.
export function helpTrigger(name, label) {
  const href = docsFor(name);
  if (!href) return null;
  const entry = SETTINGS[name] || {};
  const card = h('div', { class: 'help-card', role: 'tooltip', id: `help-${name}`, hidden: true },
    h('p', { class: 'help-title', text: entry.label || label }),
    entry.what ? h('p', { class: 'help-body', text: entry.what }) : null,
    entry.limit ? h('p', { class: 'help-limit', text: entry.limit }) : null);
  const circle = document.createElementNS('http://www.w3.org/2000/svg', 'circle');
  circle.setAttribute('cx', '12');
  circle.setAttribute('cy', '12');
  circle.setAttribute('r', '10');
  const icon = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  for (const [k, v] of Object.entries({ viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor', 'stroke-width': '2', 'stroke-linecap': 'round', 'stroke-linejoin': 'round', 'aria-hidden': 'true' })) icon.setAttribute(k, v);
  for (const d of ['M9.09 9a3 3 0 0 1 5.83 1c0 2-3 3-3 3', 'M12 17h.01']) {
    const path = document.createElementNS('http://www.w3.org/2000/svg', 'path');
    path.setAttribute('d', d);
    icon.append(path);
  }
  icon.prepend(circle);
  const link = h('a', { class: 'help-btn', href, 'aria-label': `About ${label}` }, icon);
  const box = h('span', { class: 'field-help' }, link, card);
  let showTimer = 0;
  let hideTimer = 0;
  let anim = null;
  const stop = () => { if (anim) { const a = anim; anim = null; a.cancel(); } };
  const show = () => {
    clearTimeout(hideTimer);
    if (openHelp && openHelp !== hide) openHelp();
    if (!card.hidden && link.hasAttribute('aria-describedby')) return; // fully open
    // A fade-out under way is not hidden yet: cancel it, restore the described
    // link and play the entrance again.
    stop();
    card.hidden = false;
    link.setAttribute('aria-describedby', card.id);
    // Below the icon by default; when the viewport has no room, flip it above.
    card.classList.remove('above');
    const at = box.getBoundingClientRect();
    const spot = card.getBoundingClientRect();
    if (spot.bottom > innerHeight && at.top > spot.height + 8) card.classList.add('above');
    const a = reduced()
      ? card.animate({ opacity: [0, 1] }, { duration: 160, easing: 'ease-out' })
      : card.animate({ opacity: [0, 1], transform: ['translateY(4px)', 'none'] }, { duration: 160, easing: 'cubic-bezier(.23, 1, .32, 1)' });
    anim = a;
    a.finished.catch(() => {}).then(() => { if (anim === a) anim = null; });
    openHelp = hide;
  };
  const hide = () => {
    clearTimeout(showTimer);
    if (card.hidden) return;
    if (openHelp === hide) openHelp = null;
    link.removeAttribute('aria-describedby');
    stop();
    const a = reduced()
      ? card.animate({ opacity: [1, 0] }, { duration: 120, easing: 'ease-out' })
      : card.animate({ opacity: [1, 0], transform: ['none', 'translateY(4px)'] }, { duration: 120, easing: 'ease-out' });
    anim = a;
    a.finished.catch(() => {}).then(() => { if (anim === a && !link.hasAttribute('aria-describedby')) card.hidden = true; });
  };
  // Pointer rests 120ms before the card opens and lingers 120ms after it
  // leaves; the card sits in the wrapper, so its pointer counts as inside.
  // Touch has no hover: the tap just follows the link. Keyboard shows at once.
  box.addEventListener('pointerenter', (event) => {
    if (event.pointerType === 'touch') return;
    clearTimeout(hideTimer);
    clearTimeout(showTimer);
    showTimer = setTimeout(show, 120);
  });
  box.addEventListener('pointerleave', (event) => {
    if (event.pointerType === 'touch') return;
    clearTimeout(showTimer);
    clearTimeout(hideTimer);
    hideTimer = setTimeout(hide, 120);
  });
  link.addEventListener('focus', () => { clearTimeout(showTimer); clearTimeout(hideTimer); show(); });
  link.addEventListener('blur', () => { clearTimeout(showTimer); clearTimeout(hideTimer); hide(); });
  link.addEventListener('keydown', (event) => { if (event.key === 'Escape') hide(); });
  // The card renders inside the field's label; swallow its clicks so tapping
  // the text does not focus or toggle the input behind it.
  card.addEventListener('click', (event) => event.preventDefault());
  return box;
}

export const fieldError = (err, name) => Object.assign(err, { field: name });

// A focused button that goes natively disabled drops focus to the body, so a
// keyboard save ends with focus nowhere. While it holds focus, report disabled
// with aria-disabled only; the blur listener converts that to native disabled.
const gate = (button) => {
  const off = () => (document.activeElement === button ? button.setAttribute('aria-disabled', 'true') : (button.disabled = true));
  const on = () => {
    button.removeAttribute('aria-disabled');
    button.disabled = false;
  };
  button.addEventListener('blur', () => {
    if (!button.getAttribute('aria-disabled')) return;
    button.removeAttribute('aria-disabled');
    button.disabled = true;
  });
  return { off, on };
};

export function form(fields, { submit = 'Save', done = 'Saved', kind = '', save = false, discard = '', busy, onDiscard, onSubmit }) {
  const alert = h('p', { role: 'alert', tabIndex: -1 });
  const status = h('p', { role: 'status' });
  const button = h('button', { class: `btn ${kind}`, type: 'submit', text: submit });
  const { off, on } = gate(button);
  const entries = new Map();
  let seq = 0;

  const showProblem = (f, all) => {
    const { input, message } = entries.get(f.name);
    const problem = !input.checkValidity() ? input.validationMessage : f.validate ? f.validate(all[f.name], all) || '' : '';
    message.textContent = problem;
    if (problem) {
      input.setAttribute('aria-invalid', 'true');
      input.setAttribute('aria-describedby', message.id);
    } else {
      input.removeAttribute('aria-invalid');
      input.removeAttribute('aria-describedby');
    }
    return !problem;
  };

  const discardButton = discard ? h('button', {
    class: 'btn quiet', type: 'button', text: discard, hidden: true,
    onclick: () => {
      if (button.getAttribute('aria-busy')) return;
      seq++; // cancels a pending Saved → Save revert
      for (const f of fields) {
        const input = el.elements[f.name];
        if (f.options) input.value = String(f.value ?? '');
        else if (f.type === 'lines') input.value = (f.value || []).join('\n');
        else if (f.type === 'checkbox') input.checked = Boolean(f.value);
        else input.value = f.value ?? '';
        input.removeAttribute('aria-invalid');
        input.removeAttribute('aria-describedby');
        const entry = entries.get(f.name);
        if (entry) entry.message.textContent = '';
      }
      delete el.dataset.dirty;
      if (document.activeElement === discardButton) button.focus({ preventScroll: true }); // hiding Discard drops focus; land it on Save
      discardButton.hidden = true;
      if (button.textContent !== submit) button.replaceChildren(submit);
      if (save) off();
      if (onDiscard) onDiscard(el);
    },
  }) : null;

  const markDirty = () => {
    if (!save || button.getAttribute('aria-busy')) return;
    el.dataset.dirty = 'true';
    if (button.textContent !== submit) {
      seq++;
      button.replaceChildren(submit);
    }
    on();
    if (discardButton) discardButton.hidden = false;
  };

  const rows = fields.map((f) => {
    const input = control(f);
    if (f.type !== 'checkbox') {
      const message = h('small', { class: 'field-error', id: `f-${f.name}-error` });
      entries.set(f.name, { input, message });
      input.addEventListener('blur', () => showProblem(f, values(el, fields)));
      input.addEventListener('input', () => {
        markDirty();
        if (input.getAttribute('aria-invalid')) showProblem(f, values(el, fields));
      });
      if (f.render) return f.render(input, message);
      return h('label', { class: 'field' }, h('span', { text: f.label }, helpTrigger(f.name, f.label)),
        f.type === 'password' ? revealable(input) : input,
        f.hint && h('small', { text: f.hint }), message);
    }
    input.addEventListener('change', markDirty);
    return h('label', { class: 'field check' }, input, h('span', { text: f.label }));
  });

  const el = h('form', { class: 'form', novalidate: true, onsubmit: async (event) => {
    event.preventDefault();
    // Enter on the focused, gated Save button still fires a submit: refuse it.
    if (el.getAttribute('aria-busy') || button.getAttribute('aria-disabled')) return;
    const n = ++seq;
    alert.textContent = status.textContent = '';
    const all = values(el, fields);
    let first = null;
    for (const f of fields) {
      if (f.type === 'checkbox') continue;
      if (!showProblem(f, all) && !first) first = entries.get(f.name).input;
    }
    if (first) return first.focus();
    el.setAttribute('aria-busy', 'true');
    button.setAttribute('aria-busy', 'true');
    off();
    const waiting = typeof busy === 'function' ? busy(all, el) : busy;
    crossfade(button, waiting || (save ? 'Saving…' : '…'));
    try {
      await onSubmit(values(el, fields), el);
      if (!save || done !== 'Saved') status.textContent = done;
      if (!save) {
        crossfade(button, submit);
        on();
      } else {
        delete el.dataset.dirty;
        if (discardButton) discardButton.hidden = true;
        const svg = checkSvg();
        crossfade(button, h('span', { class: 'saved' }, svg, h('span', { text: 'Saved' })));
        drawCheck(svg);
        setTimeout(() => {
          if (n !== seq || !button.isConnected) return;
          crossfade(button, submit);
          off();
        }, 2000);
      }
    } catch (err) {
      const bad = typeof err?.field === 'string' ? entries.get(err.field) : null;
      if (bad) {
        bad.message.textContent = sentence(err.message);
        bad.input.setAttribute('aria-invalid', 'true');
        bad.input.setAttribute('aria-describedby', bad.message.id);
        bad.input.focus();
        flash(bad.message);
      } else {
        alert.textContent = sentence(err.message);
        alert.focus();
        flash(alert);
      }
      crossfade(button, submit);
      on();
    } finally {
      el.removeAttribute('aria-busy');
      button.removeAttribute('aria-busy');
    }
  } }, rows, h('div', { class: 'row form-actions' }, button, discardButton), alert, status);
  el.addEventListener('reset', () => el.querySelectorAll('.pw-toggle[aria-pressed="true"]').forEach((b) => b.click()));
  if (save) off();
  return el;
}

export function disclosure(summary, ...content) {
  const body = h('div', { class: 'disclosure-body' }, content);
  const head = h('summary', null, summary);
  const el = h('details', { class: 'disclosure' }, head, body);
  let anim = null;
  let shown = false;
  const stop = () => { if (anim) { const a = anim; anim = null; a.cancel(); } };
  const run = (frames, timing) => {
    const a = body.animate(frames, timing);
    anim = a;
    a.finished.catch(() => {}).then(() => { if (anim === a) { anim = null; if (!shown) el.open = false; } });
  };
  const toggle = () => {
    const mid = anim ? getComputedStyle(body) : null; // keep the height on screen so a second click reverses from it
    stop();
    shown = !shown;
    if (shown) {
      el.open = true;
      if (reduced()) return run({ opacity: [mid ? mid.opacity : 0, 1] }, { duration: 160, easing: 'ease-out' });
      // Clipping rides in the keyframes: a static overflow would keep the body a
      // clip box once open, breaking position: sticky and focus rings inside.
      run([{ height: mid ? mid.height : '0px', opacity: mid ? mid.opacity : 0, overflow: 'hidden' },
        { height: `${body.offsetHeight}px`, opacity: 1, overflow: 'hidden' }],
        { duration: 220, easing: 'cubic-bezier(.23, 1, .32, 1)' });
    } else if (reduced()) {
      run({ opacity: [mid ? mid.opacity : 1, 0] }, { duration: 160, easing: 'ease-out' });
    } else {
      run([{ height: mid ? mid.height : `${body.offsetHeight}px`, opacity: mid ? mid.opacity : 1, overflow: 'hidden' },
        { height: 0, opacity: 0, overflow: 'hidden' }],
        { duration: 220, easing: 'cubic-bezier(.23, 1, .32, 1)' });
    }
  };
  head.addEventListener('click', (event) => { event.preventDefault(); toggle(); });
  el.addEventListener('toggle', () => { if (!anim) shown = el.open; });
  return el;
}

export function segmented({ label, options, value, onChange }) {
  const buttons = new Map(options.map(([val, text]) => [val,
    h('button', { type: 'button', role: 'radio', 'data-label': text, text, onclick: () => { set(val); if (onChange) onChange(val); } })]));
  const thumb = h('span', { class: 'seg-thumb', 'aria-hidden': 'true' });
  const el = h('div', { class: 'seg', role: 'radiogroup', 'aria-label': label }, [...buttons.values()], thumb);
  let current = options.some(([v]) => v === value) ? value : options[0]?.[0];

  // The thumb sits on a 100px base width; --x places it, --sx stretches it.
  const place = (move) => {
    const active = buttons.get(current);
    if (!active || !active.isConnected) return;
    const draw = () => {
      thumb.style.setProperty('--x', `${active.offsetLeft}px`);
      thumb.style.setProperty('--sx', String(active.offsetWidth / 100));
    };
    if (move) {
      draw();
      thumb.classList.add('moved');
      return;
    }
    thumb.classList.remove('moved');
    draw();
    void thumb.offsetWidth; // flush, so re-arming .moved cannot glide to the new spot
    thumb.classList.add('moved');
  };
  const sync = (move) => {
    for (const [val, b] of buttons) {
      b.setAttribute('aria-checked', String(val === current));
      b.tabIndex = val === current ? 0 : -1;
    }
    place(move);
  };
  const set = (v, { focus = false } = {}) => {
    if (!buttons.has(v)) return;
    current = v;
    sync(true);
    if (focus) buttons.get(v).focus();
  };
  el.addEventListener('keydown', (event) => {
    const vals = [...buttons.keys()];
    const n = vals.length;
    if (!n) return;
    const i = vals.indexOf(current);
    const next = event.key === 'ArrowLeft' ? (i + n - 1) % n : event.key === 'ArrowRight' ? (i + 1) % n
      : event.key === 'Home' ? 0 : event.key === 'End' ? n - 1 : -1;
    if (next < 0) return;
    event.preventDefault();
    set(vals[next], { focus: true });
    if (onChange) onChange(vals[next]);
  });
  const onResize = () => {
    if (!el.isConnected) return removeEventListener('resize', onResize);
    place(false);
  };
  addEventListener('resize', onResize);
  if (document.fonts) document.fonts.ready.then(() => { if (el.isConnected) place(false); });
  sync(false);
  requestAnimationFrame(() => place(false));
  return { el, get value() { return current; }, set };
}

export function action(text, run, kind = 'quiet slim', { onError } = {}) {
  const button = h('button', { class: `btn ${kind}`, type: 'button', text });
  const { off, on } = gate(button);
  button.addEventListener('click', async () => {
    if (button.getAttribute('aria-disabled')) return; // a gated button still delivers clicks; refuse them
    off();
    try {
      await run();
    } catch (err) {
      (onError || ((e) => notify(e.message, 'error')))(err);
    }
    on();
  });
  return button;
}

let dlgSeq = 0;
export function dialog({ title, body, confirm = 'Confirm', cancel = 'Cancel', danger = false, typeToConfirm = null }) {
  return new Promise((resolve) => {
    const opener = document.activeElement;
    const heading = h('h2', { class: 'dlg-title', id: `dlg-title-${++dlgSeq}`, text: title });
    const no = cancel ? h('button', { class: 'btn quiet', type: 'button', text: cancel, onclick: () => finish(false) }) : null;
    const yes = h('button', { class: `btn${danger ? ' danger' : ''}`, type: 'submit', text: confirm });
    const parts = [heading, h('div', { class: 'dlg-body' }, body)];
    let input = null;
    if (typeToConfirm != null) {
      input = h('input', { type: 'text', autocomplete: 'off', spellcheck: 'false' });
      input.addEventListener('input', () => { yes.disabled = input.value !== typeToConfirm; });
      parts.push(h('label', { class: 'field' }, h('span', null, 'Type ', h('code', { text: typeToConfirm }), ' to confirm'), input));
      yes.disabled = true;
    }
    const dlg = h('dialog', { class: `dlg${danger ? ' danger' : ''}`, 'aria-labelledby': heading.id },
      h('form', { onsubmit: (event) => { event.preventDefault(); if (!yes.disabled) finish(true); } }, parts, h('div', { class: 'row dlg-row' }, no, yes)));
    let closing = false;
    function finish(ok) {
      if (closing) return;
      closing = true;
      dlg.classList.remove('open');
      setTimeout(() => {
        dlg.close();
        dlg.remove();
        if (opener && opener.isConnected) opener.focus({ preventScroll: true });
        // The opener is usually a trigger left disabled by the caller's busy state;
        // once that continuation has re-enabled it, catch focus if it fell to the body.
        requestAnimationFrame(() => {
          const active = document.activeElement;
          if ((!active || active === document.body) && opener && opener.isConnected) opener.focus({ preventScroll: true });
        });
        resolve(ok);
      }, reduced() ? 0 : 160);
    }
    dlg.addEventListener('cancel', (event) => { event.preventDefault(); finish(false); });
    document.body.append(dlg);
    dlg.showModal();
    requestAnimationFrame(() => requestAnimationFrame(() => dlg.classList.add('open')));
    (input || (danger && no) || yes).focus();
  });
}

let toasts = null;
export function notify(message, kind = 'status') {
  if (!toasts) {
    toasts = h('div', { class: 'toasts' });
    document.body.append(toasts);
  }
  const toast = h('div', { class: `toast ${kind}`, role: kind === 'error' ? 'alert' : 'status', text: sentence(message) });
  let leaving = false;
  const leave = () => {
    if (leaving) return;
    leaving = true;
    clearTimeout(timer);
    toast.animate(reduced() ? { opacity: [1, 0] } : { opacity: [1, 0], transform: ['none', 'translateY(8px)'] }, { duration: 150, easing: 'ease-out', fill: 'forwards' })
      .finished.catch(() => {}).then(() => toast.remove());
  };
  const timer = setTimeout(leave, kind === 'error' ? 8000 : 5000);
  toast.onclick = leave;
  while (toasts.children.length >= 4) toasts.firstElementChild.remove();
  toasts.append(toast);
  toast.animate(reduced() ? { opacity: [0, 1] } : { opacity: [0, 1], transform: ['translateY(8px)', 'none'] }, { duration: reduced() ? 160 : 200, easing: 'ease-out' });
  return toast;
}

export function initTheme(button) {
  const root = document.documentElement;
  // Lucide 0.460.0 icon paths (ISC licence). CSS swaps the icons on data-theme,
  // so the button needs no JavaScript beyond this markup.
  const path = (d) => {
    const el = document.createElementNS('http://www.w3.org/2000/svg', 'path');
    el.setAttribute('d', d);
    return el;
  };
  const svg = (cls, ...children) => {
    const el = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    for (const [k, v] of Object.entries({ class: cls, viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor', 'stroke-width': '2', 'stroke-linecap': 'round', 'stroke-linejoin': 'round', 'aria-hidden': 'true' })) el.setAttribute(k, v);
    el.append(...children);
    return el;
  };
  const dot = document.createElementNS('http://www.w3.org/2000/svg', 'circle');
  dot.setAttribute('cx', '12');
  dot.setAttribute('cy', '12');
  dot.setAttribute('r', '4');
  button.replaceChildren(
    svg('ico-sun', dot, path('M12 2v2'), path('M12 20v2'), path('m4.93 4.93 1.41 1.41'), path('m17.66 17.66 1.41 1.41'),
      path('M2 12h2'), path('M20 12h2'), path('m6.34 17.66-1.41 1.41'), path('m19.07 4.93-1.41 1.41')),
    svg('ico-moon', path('M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z')));
  const apply = (theme) => {
    root.dataset.theme = theme;
    const label = theme === 'night' ? 'Switch to the day theme' : 'Switch to the night theme';
    button.setAttribute('aria-label', label);
    button.setAttribute('title', label);
  };
  let saved = null;
  try { saved = localStorage.getItem('pp-theme'); } catch (err) {}
  apply(saved || (matchMedia('(prefers-color-scheme: dark)').matches ? 'night' : 'day'));
  button.addEventListener('click', () => {
    const next = root.dataset.theme === 'night' ? 'day' : 'night';
    try { localStorage.setItem('pp-theme', next); } catch (err) {}
    apply(next);
  });
}

export function shell({ links, current, onLogout }) {
  const nav = document.querySelector('.top nav');
  const theme = h('button', { class: 'theme', type: 'button' });
  nav.replaceChildren(
    ...links.map(([href, text]) => h('a', { href, text, 'aria-current': href === current ? 'page' : null })),
    ...(onLogout ? [h('a', { href: '#', text: 'Log out', onclick: (event) => { event.preventDefault(); onLogout(); } })] : []),
    theme);
  initTheme(theme);
}

export function mount(...children) {
  const main = document.querySelector('main');
  main.replaceChildren(...children.flat(Infinity).filter(Boolean));
  return main;
}

let timer = 0;
export function every(ms, run) {
  clearInterval(timer);
  timer = setInterval(() => { if (!document.hidden) run(); }, ms);
}
export function stopPolling() {
  clearInterval(timer);
}
