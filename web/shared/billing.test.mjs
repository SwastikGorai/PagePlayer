import test, { mock } from 'node:test';
import assert from 'node:assert/strict';
import { billingBanner, billingView, handleBillingReturn, planPrice, planTable, price, subscribeDialog } from './billing.js';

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
  showModal() {} close() {}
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
  billing, plans: [free, pro], billingOn: ON,
  me: { email: 'a@example.com', plan: free, site_count: 1, chars_this_month: 50000, stored_bytes: 2048 }, api,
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

test('planTable renders the comparison rows without CTAs by default', () => {
  const t = planTable([free, pro], ON);
  for (const tr of t.querySelectorAll('tbody tr')) assert.equal(tr.children.length, 3); // feature + one cell per plan
  assert.match(t.textContent, /Characters a month/);
  assert.match(t.textContent, /\$5\.00 \/ month/);
  assert.match(t.textContent, /kokoro, chatterbox/);
  assert.ok(!/Start 7-day/.test(t.textContent));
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
  assert.match(root.textContent, /Compare plans/);
  assert.match(root.textContent, /Characters a month/);
  assert.match(root.textContent, /\$5\.00 \/ month/);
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
  const blocked = btn.click();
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
  assert.match(trial.textContent, /full paid access until your trial ends/);

  for (const [status, pattern] of [['trial_ended', /Your free trial ended/], ['ended', /Your subscription ended/]]) {
    const root = view({ status, plan: pro, price_cents: 500 }, fakeApi(() => ({})));
    assert.match(root.textContent, pattern, status);
    assert.match(root.textContent, /nothing was deleted/i, status);
    assert.match(root.textContent, /\$5\.00\/month/, status);
  }

  assert.match(view({ status: 'granted', plan: pro }, fakeApi(() => ({}))).textContent, /provided by the operator/);
  assert.match(view({ status: 'revoked', plan: pro }, fakeApi(() => ({}))).textContent, /ended by the operator/);
});



test('the active state shows the period end, next charge and usage, with no subscribe', () => {
  const root = view({
    status: 'active', plan: pro, current_period_end: '2026-12-20T10:00:00Z',
    next_charge: { cents: 500, iso: '2026-12-20T10:00:00Z', approx: false },
  }, fakeApi(() => ({})));
  assert.match(root.textContent, /Current period ends/);
  assert.match(root.textContent, /Next charge/);
  assert.match(root.textContent, /\$5\.00 on /);
  assert.match(root.textContent, /Characters this month/);
  assert.match(root.textContent, /50,000/);
  assert.match(root.textContent, /Compare plans/);
  assert.ok(!button(root, 'Subscribe'), 'an active subscription offers no subscribe');
});

test('past due, card expired and canceled offer subscribe; paused does not', () => {
  for (const status of ['past_due', 'card_expired', 'canceled']) {
    const root = view({ status, plan: pro, current_period_end: '2026-12-20T10:00:00Z' }, fakeApi(() => ({})));
    assert.ok(button(root, 'Subscribe'), status);
  }
  const paused = view({ status: 'paused', plan: pro, current_period_end: '2026-12-20T10:00:00Z' }, fakeApi(() => ({})));
  assert.ok(!button(paused, 'Subscribe'), 'paused');
});

test('an unknown mandate price is omitted, not shown as $0.00', () => {
  const gone = { ...pro, id: 'gone-1', price_cents: null, purchasable: false };
  const root = view({ status: 'ended', plan: gone, price_cents: null }, fakeApi(() => ({})));
  assert.ok(!/\$0\.00/.test(root.textContent));
  assert.ok(button(root, 'Subscribe'));
});

test('the trial state offers subscribe, and a fresh checkout gates it', () => {
  const trial = { status: 'trial', plan: pro, trial_ends_at: '2026-12-13T10:00:00Z' };
  const root = view(trial, fakeApi(() => ({})));
  assert.ok(button(root, 'Subscribe now — $5.00/month'), 'the trial offers a subscribe');

  const pending = view({ ...trial, pending_checkout: true }, fakeApi(() => ({})));
  assert.ok(button(pending, 'Cancel this attempt'));
  assert.ok(!button(pending, 'Subscribe now — $5.00/month'), 'a fresh checkout gates the button');

  const stale = view({ ...trial, pending_checkout: true, stale_auth: true }, fakeApi(() => ({})));
  assert.ok(button(stale, 'Subscribe now — $5.00/month'), 'a stale checkout reopens it');
});

test('the ended state offers a plain subscribe', () => {
  const root = view({ status: 'ended', plan: pro, price_cents: 500 }, fakeApi(() => ({})));
  assert.ok(button(root, 'Subscribe'), 'the ended state resubscribes');
});

test('the pending_auth state explains itself and offers a retry only when stale', () => {
  const root = view({ status: 'pending_auth', plan: pro, pending_checkout: true }, fakeApi(() => ({})));
  assert.match(root.textContent, /Waiting for your bank’s approval/);
  assert.ok(button(root, 'Cancel this attempt'));
  assert.ok(!button(root, 'Try again'), 'fresh: no retry');

  const stale = view({ status: 'pending_auth', plan: pro, pending_checkout: true, stale_auth: true }, fakeApi(() => ({})));
  assert.ok(button(stale, 'Try again'));
});

test('cancelling an attempt drops only the pending checkout', async () => {
  const api = fakeApi(() => ({}));
  const refreshes = [];
  const root = view({ status: 'trial', plan: pro, trial_ends_at: '2026-12-13T10:00:00Z', pending_checkout: true },
    api, { refresh: () => { refreshes.push(1); } });
  await button(root, 'Cancel this attempt').click();
  assert.deepEqual(api.calls, [{ method: 'POST', path: '/v1/me/billing/checkout/cancel', body: undefined }]);
  assert.equal(refreshes.length, 1);
});

test('the subscribe dialog previews, posts and opens the checkout', async () => {
  mock.timers.enable({ apis: ['setTimeout'] });
  try {
    const api = fakeApi((method, path) => {
      if (path.startsWith('/v1/me/billing/preview')) {
        return { next_charge_iso: '2026-12-14T10:00:00Z', next_charge_approx: false, price_cents: 500 };
      }
      return { subscription_session_id: 'sess-9', cf_env: 'sandbox' };
    });
    const seen = {};
    globalThis.Cashfree = (opts) => {
      seen.mode = opts.mode;
      return { subscriptionsCheckout: async (o) => { seen.checkout = o; return {}; } };
    };
    try {
      const flow = subscribeDialog({ plan: pro, api, refresh: () => {} });
      await new Promise((resolve) => { setImmediate(resolve); });
      assert.equal(api.calls.length, 1);
      assert.equal(api.calls[0].path, `/v1/me/billing/preview?plan_id=${pro.id}`);
      assert.match(document.body.textContent, /First charge: on .* — \$5\.00\./);
      assert.match(document.body.textContent, /3 sites · 2,000,000 characters a month/);
      assert.match(document.body.textContent, /For busy sites/);
      const [name, phone] = document.body.querySelectorAll('input');
      name.value = 'A';
      phone.value = '+15550001111';
      document.body.querySelectorAll('form')[0].listeners.submit[0]({ preventDefault() {} });
      mock.timers.tick(250);
      await flow;
      assert.deepEqual(api.calls[1], { method: 'POST', path: '/v1/me/billing/subscribe',
        body: { plan_id: 'pro-1', name: 'A', phone: '+15550001111' } });
      assert.deepEqual(seen, { mode: 'sandbox', checkout: { subsSessionId: 'sess-9', redirectTarget: '_self' } });
    } finally {
      delete globalThis.Cashfree;
      document.body.replaceChildren();
    }
  } finally {
    mock.timers.reset();
  }
});

test('the checkout return clears the flag and asks for a reconcile', async () => {
  const renders = [];
  const replaced = [];
  globalThis.location = { search: '?billing=return', hash: '', pathname: '/app/' };
  globalThis.history = { replaceState: (...args) => replaced.push(args) };
  try {
    assert.equal(await handleBillingReturn({ render: (opts) => { renders.push(opts); } }), true);
    assert.deepEqual(renders, [{ reconcile: true }]);
    assert.equal(globalThis.location.hash, '#/billing');
    assert.deepEqual(replaced, [[null, '', '/app/']]);

    globalThis.location = { search: '', hash: '#/', pathname: '/app/' };
    assert.equal(await handleBillingReturn({ render: (opts) => { renders.push(opts); } }), false);
    assert.equal(renders.length, 1);
  } finally {
    delete globalThis.location;
    delete globalThis.history;
  }
});
