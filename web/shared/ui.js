export function client({ token, onUnauthorized = () => {}, fetchFn } = {}) {
  return async function api(method, path, body) {
    const headers = {};
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    const bearer = token && token();
    if (bearer) headers.Authorization = `Bearer ${bearer}`;
    const res = await (fetchFn || fetch)(path, {
      method, headers, credentials: 'same-origin', body: body === undefined ? undefined : JSON.stringify(body),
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

function control(f) {
  const base = { name: f.name, id: `f-${f.name}`, required: f.required, disabled: f.disabled };
  if (f.options) {
    return h('select', base, f.options.map((o) => {
      const [value, label] = Array.isArray(o) ? o : [o, o];
      return h('option', { value, text: label, selected: String(value) === String(f.value ?? '') });
    }));
  }
  if (f.type === 'lines') return h('textarea', { ...base, value: (f.value || []).join('\n') });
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

export function form(fields, { submit = 'Save', done = 'Saved', kind = '', onSubmit }) {
  const alert = h('p', { role: 'alert' });
  const status = h('p', { role: 'status' });
  const button = h('button', { class: `btn ${kind}`, text: submit });
  const el = h('form', {
    onsubmit: async (event) => {
      event.preventDefault();
      alert.textContent = status.textContent = '';
      button.disabled = true;
      try {
        await onSubmit(values(el, fields), el);
        status.textContent = done;
      } catch (err) {
        alert.textContent = err.message;
      }
      button.disabled = false;
    },
  }, fields.map((f) => {
    const input = control(f);
    const hint = f.hint && h('small', { text: f.hint });
    return f.type === 'checkbox'
      ? h('label', { class: 'field check' }, input, h('span', { text: f.label }))
      : h('label', { class: 'field' }, h('span', { text: f.label }), input, hint);
  }), button, alert, status);
  return el;
}

export function action(text, run, kind = 'quiet slim') {
  const button = h('button', {
    class: `btn ${kind}`, type: 'button', text,
    onclick: async () => {
      button.disabled = true;
      try {
        await run();
      } catch (err) {
        window.alert(err.message);
      }
      button.disabled = false;
    },
  });
  return button;
}

export function confirmTyped(word, what) {
  return window.prompt(`${what}\n\nThis cannot be undone. Type ${word} to confirm.`) === word;
}

export function initTheme(button) {
  const root = document.documentElement;
  const apply = (theme) => {
    root.dataset.theme = theme;
    button.textContent = theme === 'night' ? 'Day' : 'Night';
    button.setAttribute('aria-label', theme === 'night' ? 'Switch to the day theme' : 'Switch to the night theme');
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
