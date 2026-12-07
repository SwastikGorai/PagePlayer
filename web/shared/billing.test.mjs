import test, { mock } from 'node:test';
import assert from 'node:assert/strict';
import { billingBanner, billingView, planPrice, price } from './billing.js';

// A DOM just complete enough for h(), action() and notify(): billing.js and
// the ui.js kit it uses never touch anything richer at render time.
class El {
  constructor(tag) {
    this.tagName = tag.toUpperCase();
    this.children = [];
    this.attrs = {};
    this.listeners = {};
    this.className = '';
    for (const key of ['id', 'name', 'title', 'href', 'type', 'value', 'checked', 'disabled', 'hidden', 'placeholder', 'min', 'max', 'step', 'minLength', 'maxLength', 'pattern', 'autocomplete']) {
      this[key] = undefined;
    }
    this.classList = { add() {}, remove() {}, contains: () => false, toggle() {} };
    this.dataset = {};
    this.style = { setProperty() {} };
  }
  append(...nodes) {
    for (const n of nodes.flat(Infinity)) {
      if (n == null || n === false) continue;
      if (n instanceof El) n.parentNode = this;
      this.children.push(n);
    }
  }
  replaceChildren(...nodes) {
    this.children = [];
    this.append(...nodes);
  }
  get textContent() {
    return this.children.map((c) => (c instanceof El ? c.textContent : String(c))).join('');
  }
  set textContent(v) {
    this.children = [String(v)];
  }
  setAttribute(key, value) { this.attrs[key] = value === true ? '' : String(value); }
  getAttribute(key) { return key in this.attrs ? this.attrs[key] : null; }
  removeAttribute(key) { delete this.attrs[key]; }
  hasAttribute(key) { return key in this.attrs; }
  addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn); }
  click() {
    if (this.disabled) return Promise.resolve();
    return Promise.all((this.listeners.click || []).map((fn) => fn({ preventDefault() {} })));
  }
  focus() {} blur() {}
  remove() {
    if (this.parentNode) this.parentNode.children = this.parentNode.children.filter((c) => c !== this);
  }
  get isConnected() { return this.parentNode != null; }
  animate() { return { finished: Promise.resolve(), cancel() {} }; }
  getBoundingClientRect() { return { top: 0, bottom: 0, left: 0, right: 0, width: 0, height: 0 }; }
  querySelectorAll(sel) {
    const out = [];
    for (const c of this.children) {
      if (!(c instanceof El)) continue;
      const hit = sel[0] === '.' ? c.className.split(/\s+/).includes(sel.slice(1)) : c.tagName === sel.toUpperCase();
      if (hit) out.push(c);
      out.push(...c.querySelectorAll(sel));
    }
    return out;
  }
}

globalThis.document = {
  createElement: (tag) => new El(tag),
  createElementNS: () => new El('svg'),
  body: new El('body'),
  activeElement: null,
  hidden: false,
};
globalThis.matchMedia = () => ({ matches: false });
globalThis.requestAnimationFrame = (fn) => fn();

const pro = { id: 'pro-1', slug: 'pro', name: 'Pro', price_label: 'Pro', description: 'For busy sites', price_cents: 500, purchasable: true, max_sites: 3, chars_per_month: 2000000, max_new_posts_per_day: 100, engines: ['kokoro', 'chatterbox'] };
const free = { id: 'free-1', slug: 'free', name: 'Free', price_label: 'Free', price_cents: null, purchasable: false, max_sites: 1, chars_per_month: 200000, max_new_posts_per_day: 20, engines: ['kokoro'] };
const ON = { on: true, trial_days: 7 };

const fakeApi = (handler) => {
  const calls = [];
  const api = async (method, path, body) => {
    calls.push({ method, path, body });
    return handler(method, path, body);
  };
  api.calls = calls;
  return api;
};

const view = (billing, api, extra = {}) => billingView({
  billing, plans: [free, pro], billingOn: ON, me: { email: 'a@example.com' }, api,
  refresh: extra.refresh || (() => {}), ...extra.ctx,
});

const button = (root, text) => root.querySelectorAll('button').find((b) => b.textContent.includes(text));

test('price formats USD cents', () => {
  assert.equal(price(500), '$5.00');
  assert.equal(price(5), '$0.05');
  assert.equal(price(120000), '$1200.00');
});

test('planPrice shows the line, Free, or nothing', () => {
  assert.match(planPrice(pro, ON).textContent, /\$5\.00 \/ month/);
  assert.match(planPrice(pro, ON).textContent, /7-day free trial/);
  assert.equal(planPrice({ ...pro, price_cents: null }, ON).textContent, 'Free');
  assert.equal(planPrice({ ...pro, purchasable: false }, ON), null);
  assert.equal(planPrice(pro, { on: false, trial_days: 7 }), null);
  assert.equal(planPrice(pro, undefined), null);
});

test('the banner carries the state, quietly', () => {
  const cases = [
    ['trial', /free trial ends/, /first charge lands on your trial end date/],
    ['past_due', /couldn’t process your last payment/, /warn/],
    ['card_expired', /card expired/, /warn/],
    ['paused', /paused — no new charges/],
    ['trial_ended', /free trial ended/],
    ['ended', /subscription ended/],
  ];
  for (const [status, ...patterns] of cases) {
    const banner = billingBanner({ on: true, status, trial_ends_at: '2026-12-13T10:00:00Z', current_period_end: '2026-12-20T10:00:00Z' });
    for (const p of patterns) {
      if (String(p) === '/warn/') assert.match(banner.className, /warn/);
      else assert.match(banner.textContent, p);
    }
  }
  for (const status of ['none', 'active', 'granted', 'revoked', 'pending_auth']) {
    assert.equal(billingBanner({ on: true, status }), null, status);
  }
  assert.equal(billingBanner({ on: false, status: 'trial' }), null);
});

test('the none state offers a trial on purchasable plans only', () => {
  const root = view({ status: 'none', plan: free }, fakeApi(() => ({})));
  assert.match(root.textContent, /No card required/);
  const cards = root.querySelectorAll('.card');
  assert.equal(cards.length, 2);
  assert.match(cards[0].textContent, /Free/);
  assert.match(cards[1].textContent, /\$5\.00 \/ month/);
  const buttons = root.querySelectorAll('button').filter((b) => b.textContent.includes('Start 7-day free trial'));
  assert.equal(buttons.length, 1);
});

test('the trial copy follows the configured trial length', () => {
  const root = view({ status: 'none', plan: free }, fakeApi(() => ({})), { ctx: { billingOn: { on: true, trial_days: 3 } } });
  assert.match(root.textContent, /free for 3 days/);
  assert.ok(root.querySelectorAll('button').some((b) => b.textContent.includes('Start 3-day free trial')));
});

test('starting a trial posts once and refreshes once', async () => {
  let release;
  const api = fakeApi(() => new Promise((resolve) => { release = resolve; }));
  const refresh = [];
  const root = view({ status: 'none', plan: free }, api, { refresh: () => { refresh.push(1); } });
  const btn = button(root, 'Start 7-day free trial');

  const first = btn.click();
  const blocked = btn.click(); // a second click while the request is in flight
  await blocked;
  assert.equal(api.calls.length, 1);
  assert.deepEqual(api.calls[0], { method: 'POST', path: '/v1/me/billing/trial', body: { plan_id: pro.id } });

  release({});
  await first;
  assert.equal(refresh.length, 1);
});

test('a rejected trial notifies once and refetches', async () => {
  mock.timers.enable({ apis: ['setTimeout'] });
  try {
    const api = fakeApi(() => { throw Object.assign(new Error('this account already used its trial'), { status: 409 }); });
    const refresh = [];
    const root = view({ status: 'none', plan: free }, api, { refresh: () => { refresh.push(1); } });

    await button(root, 'Start 7-day free trial').click();
    assert.equal(document.body.querySelectorAll('.toast').length, 1);
    assert.match(document.body.querySelectorAll('.toast')[0].textContent, /already used its trial/);
    assert.equal(refresh.length, 1);
    mock.timers.tick(9000);
  } finally {
    mock.timers.reset();
  }
});

test('an unverified address shows the confirm notice', async () => {
  const api = fakeApi(() => { throw Object.assign(new Error('confirm your email address before starting a trial'), { status: 403 }); });
  const root = view({ status: 'none', plan: free }, api);
  const notice = root.querySelectorAll('.notice')[0];
  assert.equal(notice.hidden, true);

  await button(root, 'Start 7-day free trial').click();
  assert.equal(notice.hidden, false);
  assert.match(notice.textContent, /a@example\.com/);
  assert.equal(document.body.querySelectorAll('.toast').length, 0);
});

test('the page states render their copy', () => {
  const trial = view({ status: 'trial', plan: pro, trial_ends_at: '2026-12-13T10:00:00Z' }, fakeApi(() => ({})));
  assert.equal(trial.querySelectorAll('.chip')[0].textContent, 'Free trial');
  assert.match(trial.textContent, /Trial ends/);
  assert.match(trial.textContent, /you keep full access until then/);

  for (const [status, pattern] of [['trial_ended', /Your free trial ended/], ['ended', /Your subscription ended/]]) {
    const root = view({ status, plan: pro, price_cents: 500 }, fakeApi(() => ({})));
    assert.match(root.textContent, pattern, status);
    assert.match(root.textContent, /nothing was deleted/i, status);
    assert.match(root.textContent, /\$5\.00\/month/, status);
  }

  assert.match(view({ status: 'granted', plan: pro }, fakeApi(() => ({}))).textContent, /provided by the operator/);
  assert.match(view({ status: 'revoked', plan: pro }, fakeApi(() => ({}))).textContent, /ended by the operator/);
});
