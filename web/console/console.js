import { action, cap, card, chip, client, confirmTyped, every, form, h, mount, num, route, shell, size, stopPolling, table, when } from '/ui/ui.js';
import { secretPanel, siteView } from '/ui/site.js';

const KEY = 'pp-admin-token';
const store = {
  get: () => { try { return sessionStorage.getItem(KEY); } catch (err) { return null; } },
  set: (v) => { try { v ? sessionStorage.setItem(KEY, v) : sessionStorage.removeItem(KEY); } catch (err) {} },
};
const api = client({ token: store.get, onUnauthorized: () => store.set(null) });
const LINKS = [['#/', 'Overview'], ['#/accounts', 'Accounts'], ['#/plans', 'Plans'], ['#/sites', 'Sites']];
const STATUS_KIND = { active: 'ok', pending: 'warn', suspended: 'warn' };
let fresh = null;

function gate(message) {
  shell({ links: [] });
  mount(
    h('h1', { text: 'Operator console' }),
    h('p', { class: 'lede', text: 'Enter the admin token (ADMIN_TOKEN). It is kept for this browser tab only.' }),
    message && h('p', { class: 'notice', text: message }),
    form([{ name: 'token', label: 'Admin token', type: 'password', required: true, autocomplete: 'off' }], {
      submit: 'Open console', done: '',
      onSubmit: async (v) => {
        store.set(v.token);
        await api('GET', '/admin/overview');
        render();
      },
    }));
}

async function overview() {
  const box = h('div');
  const load = async () => {
    const [o, health] = await Promise.all([api('GET', '/admin/overview'), fetch('/healthz').then((r) => r.json())]);
    const ok = (state) => chip(state === 'ok' ? 'ok' : 'failing', state === 'ok' ? 'ok' : 'warn');
    box.replaceChildren(
      o.accounts.pending > 0 ? h('p', { class: 'notice' }, `${num(o.accounts.pending)} accounts are waiting for approval. `, h('a', { href: '#/accounts/pending', text: 'Review them' })) : '',
      h('div', { class: 'cards' },
        card('Sign-ups', o.signup_mode, h('div', { class: 'small muted', text: 'SIGNUP_MODE' })),
        card('Accounts', num(o.accounts.active), h('div', { class: 'small muted', text: `${num(o.accounts.pending)} pending, ${num(o.accounts.suspended)} suspended` })),
        card('Sites', num(o.sites)),
        card('Characters today', num(o.chars_today), h('div', { class: 'small muted', text: `${num(o.chars_this_month)} this month` }))),
      h('h2', { text: 'Queue' }),
      table(['Engine', 'State', 'Jobs'], o.jobs.map((j) => [j.engine, j.status, num(j.count)]), 'No jobs are queued or running.'),
      h('h2', { text: 'Health' }),
      table(['Part', 'State', 'Detail'], [
        ['Database', ok(health.database), health.database === 'ok' ? '' : health.database],
        ['Blob store', ok(health.blob_store), health.blob_store === 'ok' ? '' : health.blob_store],
        ['ffmpeg', ok(health.ffmpeg), health.ffmpeg === 'ok' ? '' : health.ffmpeg],
        ...health.tts.map((e) => [`Voice engine ${e.engine || ''} ${e.url || ''}`, chip(e.ready ? 'ok' : 'not ready', e.ready ? 'ok' : 'warn'), e.error || '']),
      ]),
      h('p', { class: 'small muted', text: `Version ${health.version}. Refreshes every 15 seconds.` }));
  };
  mount(h('h1', { text: 'Overview' }), box);
  await load();
  every(15000, () => load().catch(() => {}));
}

async function accounts(status = '', q = '') {
  const [rows, plans] = await Promise.all([
    api('GET', `/admin/accounts?status=${encodeURIComponent(status)}&q=${encodeURIComponent(q)}`), api('GET', '/admin/plans'),
  ]);
  const patch = (id, body) => api('PATCH', `/admin/accounts/${id}`, body).then(render);
  mount(
    h('h1', { text: 'Accounts' }),
    form([
      { name: 'status', label: 'State', options: [['', 'All'], 'pending', 'active', 'suspended'], value: status },
      { name: 'q', label: 'Email contains', value: q },
    ], { submit: 'Filter', done: '', kind: 'quiet', onSubmit: async (v) => { location.hash = `#/accounts/${v.status || 'all'}/${encodeURIComponent(v.q)}`; } }),
    h('h2', { text: `${rows.length} accounts` }),
    table(['Email', 'State', 'Plan', 'Sites', 'Characters this month', 'Audio stored', 'Actions'], rows.map((a) => [
      [h('a', { href: `#/sites/by/${a.id}`, text: a.email }), h('div', { class: 'small muted', text: `since ${when(a.created_at)}` })],
      chip(a.status, STATUS_KIND[a.status]),
      h('select', { 'aria-label': `Plan for ${a.email}`, onchange: (e) => patch(a.id, { plan_id: e.target.value }).catch((err) => window.alert(err.message)) },
        plans.map((p) => h('option', { value: p.id, text: p.name, selected: p.id === a.plan_id }))),
      num(a.site_count),
      num(a.chars_this_month),
      size(a.stored_bytes),
      h('div', { class: 'row' },
        a.status !== 'active' && action(a.status === 'pending' ? 'Approve' : 'Reactivate', () => patch(a.id, { status: 'active' })),
        a.status !== 'suspended' && action('Suspend', () => patch(a.id, { status: 'suspended' })),
        action('Reset link', async () => {
          const { url } = await api('POST', `/admin/accounts/${a.id}/reset-link`);
          window.prompt(`Send this link to ${a.email}. It lets them choose a new password, once, within 24 hours.`, url);
        }),
        action('Delete', async () => {
          if (!confirmTyped(a.email, `Delete ${a.email} and all its sites?`)) return;
          await api('DELETE', `/admin/accounts/${a.id}`);
          render();
        }, 'danger slim')),
    ]), 'No accounts match.'));
}

const PLAN_FIELDS = (p) => [
  { name: 'name', label: 'Name', value: p.name, required: true },
  { name: 'description', label: 'Description', value: p.description },
  { name: 'price_label', label: 'Price text', value: p.price_label, hint: 'Shown as written, for example $9 / month. Nothing is charged.' },
  { name: 'max_sites', label: 'Sites', type: 'number', value: p.max_sites ?? 0, min: 0, hint: '0 means no limit.' },
  { name: 'chars_per_month', label: 'Characters per month', type: 'number', value: p.chars_per_month ?? 0, min: 0, hint: '0 means no limit. An article of 1,500 words is about 9,000 characters.' },
  { name: 'max_new_posts_per_day', label: 'New articles per day, per site', type: 'number', value: p.max_new_posts_per_day ?? 0, min: 0, hint: '0 uses MAX_NEW_POSTS_PER_SITE_PER_DAY.' },
  { name: 'engines', label: 'Voice engines, one per line', type: 'lines', value: p.engines || [], hint: 'Empty means every engine.' },
  { name: 'sort', label: 'Position in the list', type: 'number', value: p.sort ?? 0 },
  { name: 'is_public', label: 'Show on the sign-up page', type: 'checkbox', value: p.is_public ?? true },
  { name: 'is_default', label: 'Give this plan to new accounts', type: 'checkbox', value: p.is_default },
];

async function plans(id) {
  const all = await api('GET', '/admin/plans');
  if (id) {
    const plan = id === 'new' ? {} : all.find((p) => p.id === id);
    if (!plan) throw new Error('No such plan.');
    const fields = PLAN_FIELDS(plan);
    if (id === 'new') fields.unshift({ name: 'slug', label: 'Short name', required: true, pattern: '[a-z0-9]([a-z0-9]|-){0,62}', hint: 'Lowercase letters, digits and dashes. Cannot be changed.' });
    return mount(
      h('p', { class: 'small' }, h('a', { href: '#/plans', text: '← All plans' })),
      h('h1', { text: id === 'new' ? 'New plan' : plan.name }),
      id !== 'new' && h('p', { class: 'lede', text: 'Changes apply at once to every account on this plan. Lowering a limit deletes nothing.' }),
      form(fields, {
        submit: id === 'new' ? 'Create plan' : 'Save plan',
        onSubmit: async (v) => {
          if (id === 'new') { await api('POST', '/admin/plans', v); location.hash = '#/plans'; } else await api('PATCH', `/admin/plans/${id}`, v);
        },
      }));
  }
  mount(
    h('h1', { text: 'Plans' }),
    table(['Plan', 'Sites', 'Characters a month', 'New articles a day', 'Engines', ''], all.map((p) => [
      [h('a', { href: `#/plans/${p.id}`, text: p.name }), ' ', p.is_default && chip('default', 'ok'), ' ', !p.is_public && chip('hidden')],
      cap(p.max_sites), cap(p.chars_per_month), p.max_new_posts_per_day ? num(p.max_new_posts_per_day) : 'default',
      p.engines.length ? p.engines.join(', ') : 'all', p.price_label,
    ])),
    h('p', null, h('a', { class: 'btn', href: '#/plans/new', text: 'New plan' })));
}

async function sites(accountID = '') {
  const rows = await api('GET', `/admin/sites?account=${encodeURIComponent(accountID)}`);
  mount(
    h('h1', { text: accountID ? 'Sites of one account' : 'Sites' }),
    accountID && h('p', { class: 'small' }, h('a', { href: '#/sites', text: 'Show all sites' })),
    table(['Site', 'Owner', 'Domains', 'State'], rows.map((s) => [
      h('a', { href: `#/sites/${s.id}/install`, text: s.name }),
      s.account_email || h('span', { class: 'muted', text: 'operator' }),
      [...s.domains, ...s.pending_domains.map((d) => `${d} (not verified)`)].join(', '),
      chip(s.status, s.status === 'active' ? 'ok' : 'warn'),
    ]), 'No sites.'),
    !accountID && [
      h('h2', { text: 'Add an operator site' }),
      h('p', { class: 'lede', text: 'Belongs to no account, has no plan limits, and its domains need no verification.' }),
      form([
        { name: 'name', label: 'Name', required: true },
        { name: 'slug', label: 'Short name', required: true, pattern: '[a-z0-9]([a-z0-9]|-){0,62}', hint: 'Becomes the feed address. Cannot be changed.' },
        { name: 'domains', label: 'Domains, one per line', type: 'lines', required: true },
      ], { submit: 'Add site', done: '', onSubmit: async (v) => { fresh = await api('POST', '/admin/sites', v); location.hash = `#/sites/${fresh.id}/install`; } }),
    ]);
}

async function sitePage(id, tab) {
  const [site, engines, owners] = await Promise.all([api('GET', `/admin/sites/${id}`), api('GET', '/admin/engines'), api('GET', '/admin/sites')]);
  const secret = fresh && fresh.id === id ? fresh.secret : null;
  if (!secret) fresh = null;
  site.account_email = (owners.find((s) => s.id === id) || {}).account_email;
  mount(
    h('p', { class: 'small' }, h('a', { href: '#/sites', text: '← All sites' })),
    secret && secretPanel(secret),
    siteView({
      api, base: `/admin/sites/${id}`, site, tab, engines, operator: true,
      link: (t) => `#/sites/${id}/${t}`, reload: render, afterDelete: () => { location.hash = '#/sites'; },
    }));
}

async function render() {
  stopPolling();
  if (!store.get()) return gate();
  const [page = '', a, b] = route(location.hash);
  const current = LINKS.some(([href]) => href === `#/${page}`) ? `#/${page}` : '#/';
  shell({ links: LINKS, current, onLogout: () => { store.set(null); render(); } });
  try {
    if (page === 'accounts') return await accounts(a && a !== 'all' ? a : '', b || '');
    if (page === 'plans') return await plans(a);
    if (page === 'sites' && a === 'by') return await sites(b);
    if (page === 'sites' && a) return await sitePage(a, b);
    if (page === 'sites') return await sites();
    return await overview();
  } catch (err) {
    if (err.status === 401) return gate('That token was not accepted.');
    if (err.status === 404 && /admin API is disabled/.test(err.message)) return gate('The admin API is disabled: set ADMIN_TOKEN on the server and restart it.');
    mount(h('h1', { text: 'Something went wrong' }), h('p', { role: 'alert', text: err.message }), h('p', null, action('Try again', render, 'quiet')));
  }
}

addEventListener('hashchange', render);
render();
