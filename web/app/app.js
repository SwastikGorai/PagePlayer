import { action, cap, card, chip, client, confirmTyped, form, h, mount, num, route, shell, stopPolling, table } from '/ui/ui.js';
import { secretPanel, siteView } from '/ui/site.js';

let me = null;
let fresh = null;
const api = client({ onUnauthorized: () => { me = null; } });

const NOTICES = {
  pending: 'Your account is waiting for approval. You can look around, but you cannot add a site yet.',
  suspended: 'Your account is suspended. Your sites make no new audio. Contact the person who runs this service.',
};

function planFacts(plan) {
  return h('ul', null,
    h('li', { text: `${cap(plan.max_sites)} ${plan.max_sites === 1 ? 'site' : 'sites'}` }),
    h('li', { text: `${cap(plan.chars_per_month)} characters a month` }),
    plan.max_new_posts_per_day > 0 && h('li', { text: `${num(plan.max_new_posts_per_day)} new articles a day per site` }),
    h('li', { text: plan.engines.length ? `Voices: ${plan.engines.join(', ')}` : 'Every voice engine' }));
}

async function signedOut(view) {
  shell({ links: [['#/login', 'Log in'], ['#/signup', 'Sign up']], current: `#/${view}` });
  const { signup_mode: mode, plans } = await api('GET', '/v1/plans');
  const credentials = (autocomplete) => [
    { name: 'email', label: 'Email', type: 'email', required: true, autocomplete: 'username' },
    { name: 'password', label: 'Password', type: 'password', required: true, minLength: 10, maxLength: 72, autocomplete, hint: '10 to 72 characters.' },
  ];
  const enter = (path) => async (v) => { me = await api('POST', path, v); location.hash = '#/'; render(); };
  const signup = mode === 'closed'
    ? h('p', { class: 'notice', text: 'Sign-ups are closed on this service. If you already have an account, log in.' })
    : [
      mode === 'approval' && h('p', { class: 'notice', text: 'New accounts are approved by a person before they can add a site.' }),
      form(credentials('new-password'), { submit: 'Create account', done: '', onSubmit: enter('/v1/auth/signup') }),
    ];
  mount(
    h('h1', { text: view === 'signup' ? 'Give your articles a voice' : 'Log in' }),
    h('p', { class: 'lede', text: 'Add one tag to your pages. Visitors press play and hear the article; podcast apps get a feed.' }),
    view === 'signup'
      ? [h('div', { class: 'plans' }, plans.map((p) => h('div', { class: 'card' },
        h('div', { class: 'label', text: p.price_label || 'Plan' }), h('h3', { text: p.name }),
        p.description && h('p', { class: 'small', text: p.description }), planFacts(p)))), signup]
      : form(credentials('current-password'), { submit: 'Log in', done: '', onSubmit: enter('/v1/auth/login') }));
}

function overview(sites) {
  const { plan } = me;
  const used = me.chars_this_month;
  const meter = plan.chars_per_month > 0 && h('meter', {
    min: 0, max: plan.chars_per_month, value: Math.min(used, plan.chars_per_month),
    high: plan.chars_per_month * 0.8, 'aria-label': 'Characters used this month',
  });
  mount(
    h('h1', { text: 'Overview' }),
    h('p', { class: 'lede', text: me.email }),
    NOTICES[me.status] && h('p', { class: 'notice', text: NOTICES[me.status] }),
    plan.max_sites > 0 && me.site_count > plan.max_sites && h('p', { class: 'notice', text: 'You have more sites than your plan allows. They keep working, but you cannot add another.' }),
    h('div', { class: 'cards' },
      card('Plan', plan.name, plan.price_label && h('div', { class: 'small muted', text: plan.price_label })),
      card('Characters this month', num(used), h('div', { class: 'small muted', text: `of ${cap(plan.chars_per_month)}` }), meter),
      card('Sites', num(me.site_count), h('div', { class: 'small muted', text: `of ${cap(plan.max_sites)}` })),
      card('Voice engines', plan.engines.length ? plan.engines.join(', ') : 'All')),
    h('h2', { text: 'Your sites' }),
    siteTable(sites),
    h('p', null, h('a', { class: 'btn', href: '#/sites', text: sites.length ? 'Manage sites' : 'Add your first site' })));
}

function siteTable(sites) {
  return table(['Site', 'Domains', 'State'], sites.map((s) => [
    h('a', { href: `#/sites/${s.id}/install`, text: s.name }),
    [...s.domains, ...s.pending_domains].join(', '),
    s.pending_domains.length ? chip('needs verification', 'warn') : chip(s.status, s.status === 'active' ? 'ok' : 'warn'),
  ]), 'No sites yet.');
}

function sitesPage(sites) {
  mount(
    h('h1', { text: 'Sites' }),
    siteTable(sites),
    h('h2', { text: 'Add a site' }),
    me.status !== 'active'
      ? h('p', { class: 'notice', text: NOTICES[me.status] })
      : form([
        { name: 'name', label: 'Name', required: true, hint: 'Shown to you and used as the podcast title until you set one.' },
        { name: 'slug', label: 'Short name', required: true, pattern: '[a-z0-9]([a-z0-9]|-){0,62}', hint: 'Lowercase letters, digits and dashes. It becomes the feed address and cannot be changed.' },
        { name: 'domain', label: 'Domain', required: true, placeholder: 'blog.example.com', hint: 'The hostname only, without https://.' },
      ], {
        submit: 'Add site', done: '',
        onSubmit: async (v) => {
          fresh = await api('POST', '/v1/me/sites', { name: v.name, slug: v.slug, domains: [v.domain] });
          location.hash = `#/sites/${fresh.id}/install`;
        },
      }));
}

async function sitePage(id, tab) {
  const [site, engines] = await Promise.all([api('GET', `/v1/me/sites/${id}`), api('GET', '/v1/me/engines')]);
  const secret = fresh && fresh.id === id ? fresh.secret : null;
  if (!secret) fresh = null;
  mount(
    h('p', { class: 'small' }, h('a', { href: '#/sites', text: '← All sites' })),
    secret && secretPanel(secret),
    siteView({
      api, base: `/v1/me/sites/${id}`, site, tab, engines, operator: false,
      link: (t) => `#/sites/${id}/${t}`, reload: render, afterDelete: () => { location.hash = '#/sites'; },
    }));
}

function accountPage() {
  mount(
    h('h1', { text: 'Account' }),
    h('p', { class: 'lede', text: me.email }),
    h('h2', { text: 'Change password' }),
    form([
      { name: 'current_password', label: 'Current password', type: 'password', required: true, autocomplete: 'current-password' },
      { name: 'new_password', label: 'New password', type: 'password', required: true, minLength: 10, maxLength: 72, autocomplete: 'new-password', hint: '10 to 72 characters. Other devices are logged out.' },
    ], { submit: 'Change password', done: 'Password changed', onSubmit: async (v, el) => { await api('PATCH', '/v1/me', v); el.reset(); } }),
    h('h2', { text: 'Delete account' }),
    h('p', { class: 'lede', text: 'Deletes your account, every site, their audio and their podcast feeds.' }),
    form([{ name: 'password', label: 'Password', type: 'password', required: true, autocomplete: 'current-password' }], {
      submit: 'Delete my account', kind: 'danger', done: '',
      onSubmit: async (v) => {
        if (!confirmTyped(me.email, 'Delete your account and all its sites?')) return;
        await api('DELETE', '/v1/me', v);
        me = null;
        location.hash = '#/signup';
        render();
      },
    }));
}

async function logout() {
  await api('POST', '/v1/auth/logout').catch(() => {});
  me = null;
  location.hash = '#/login';
  render();
}

async function render() {
  stopPolling();
  const [page = '', id, tab] = route(location.hash);
  try {
    me = await api('GET', '/v1/me').catch((err) => { if (err.status === 401) return null; throw err; });
    if (!me) return await signedOut(page === 'signup' ? 'signup' : 'login');
    const current = page === 'sites' || page === 'account' ? `#/${page}` : '#/';
    shell({ links: [['#/', 'Overview'], ['#/sites', 'Sites'], ['#/account', 'Account']], current, onLogout: logout });
    if (page === 'sites' && id) return await sitePage(id, tab);
    if (page === 'account') return accountPage();
    const sites = await api('GET', '/v1/me/sites');
    return page === 'sites' ? sitesPage(sites) : overview(sites);
  } catch (err) {
    mount(h('h1', { text: 'Something went wrong' }), h('p', { role: 'alert', text: err.message }),
      h('p', null, action('Try again', render, 'quiet')));
  }
}

addEventListener('hashchange', render);
render();
