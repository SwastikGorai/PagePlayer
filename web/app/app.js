import { action, cap, card, chip, client, dialog, docsLinks, every, form, h, mount, notify, num, route, sectionNav, sentence, shell, size, stopPolling, table } from '/ui/ui.js';
import { secretPanel, siteView } from '/ui/site.js';
import { billingBanner, billingView, handleBillingReturn, planTable } from '/ui/billing.js';

let me = null;
let fresh = null;
let shellFor = null;
let shellView = null;
let saves = 0; // bumped whenever a site is stored through setSite; stale revalidations drop out
let applying = false; // true while revalidate writes its own response back through setSite
const cache = new Map();
const api = client({ onUnauthorized: () => { me = null; } });

const NOTICES = {
  pending: 'Your account is waiting for approval. You can look around, but you cannot add a site yet.',
  suspended: 'Your account is suspended. Your sites make no new audio. Contact the person who runs this service.',
};

const SIGNED_OUT = [['#/login', 'Log in'], ['#/signup', 'Sign up']];
const PROVIDERS = {
  google: { name: 'Google', paths: [
    ['#4285F4', 'M23.5 12.27c0-.85-.08-1.67-.22-2.45H12v4.64h6.45a5.5 5.5 0 0 1-2.4 3.62v3h3.88c2.27-2.09 3.57-5.17 3.57-8.81z'],
    ['#34A853', 'M12 24c3.24 0 5.96-1.07 7.94-2.9l-3.88-3.01c-1.07.72-2.45 1.15-4.06 1.15-3.13 0-5.78-2.11-6.72-4.95H1.27v3.1A12 12 0 0 0 12 24z'],
    ['#FBBC05', 'M5.28 14.29a7.2 7.2 0 0 1 0-4.58V6.61H1.27a12 12 0 0 0 0 10.78l4.01-3.1z'],
    ['#EA4335', 'M12 4.77c1.76 0 3.34.61 4.59 1.8l3.44-3.44A11.5 11.5 0 0 0 12 0 12 12 0 0 0 1.27 6.61l4.01 3.1C6.22 6.88 8.87 4.77 12 4.77z'],
  ] },
  github: { name: 'GitHub', paths: [
    ['currentColor', 'M12 .3a12 12 0 0 0-3.8 23.38c.6.12.83-.26.83-.57L9 21.07c-3.34.72-4.04-1.61-4.04-1.61-.55-1.39-1.34-1.76-1.34-1.76-1.08-.74.09-.73.09-.73 1.2.09 1.83 1.24 1.83 1.24 1.07 1.83 2.81 1.3 3.5 1 .1-.78.42-1.31.76-1.61-2.67-.3-5.47-1.33-5.47-5.93 0-1.31.47-2.38 1.24-3.22-.14-.3-.54-1.52.1-3.18 0 0 1-.32 3.3 1.23a11.5 11.5 0 0 1 6 0c2.28-1.55 3.29-1.23 3.29-1.23.64 1.66.24 2.88.12 3.18a4.65 4.65 0 0 1 1.23 3.22c0 4.61-2.8 5.63-5.48 5.92.42.36.81 1.1.81 2.22l-.01 3.29c0 .31.2.69.82.57A12 12 0 0 0 12 .3z'],
  ] },
};

function providerIcon({ paths }) {
  const ns = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(ns, 'svg');
  svg.setAttribute('viewBox', '0 0 24 24');
  svg.setAttribute('aria-hidden', 'true');
  for (const [fill, d] of paths) {
    const path = document.createElementNS(ns, 'path');
    path.setAttribute('fill', fill);
    path.setAttribute('d', d);
    svg.append(path);
  }
  return svg;
}

function providerButtons(providers, verb) {
  const known = providers.filter((p) => PROVIDERS[p]);
  if (!known.length) return false;
  return h('div', { class: 'providers' },
    h('p', { class: 'small muted', id: 'providers-label', text: `${verb} with` }),
    h('div', { class: 'provider-row', role: 'group', 'aria-labelledby': 'providers-label' }, known.map((p) =>
      h('a', { class: 'provider', href: `/v1/auth/${p}/start`, 'aria-label': `${verb} with ${PROVIDERS[p].name}`, title: `${verb} with ${PROVIDERS[p].name}` },
        providerIcon(PROVIDERS[p])))),
    h('p', { class: 'divider small muted' }, h('span', { text: 'or use your email' })));
}
const TITLES = { signup: 'Give your articles a voice', login: 'Log in', forgot: 'Reset your password' };

// Narrow centred column for the signed-out pages, so heading, lede and form align.
const authShell = (...children) => h('div', { class: 'auth-shell' }, ...children);
const newPassword = { name: 'password', label: 'Password', type: 'password', required: true, minLength: 10, maxLength: 72, autocomplete: 'new-password', hint: '10 to 72 characters.' };

function verifyNotice() {
  return h('p', { class: 'notice' }, `Confirm your email address before adding a site. We sent a link to ${me.email}. `,
    action('Send it again', async () => { await api('POST', '/v1/me/verify-email'); notify('Mail sent.'); }));
}

async function verifyPage(token) {
  await api('POST', '/v1/auth/verify', { token });
  mount(authShell(h('h1', { text: 'Email confirmed' }), h('p', null, h('a', { class: 'btn', href: me ? '#/' : '#/login', text: me ? 'Continue' : 'Log in' }))));
}

function resetPage(token) {
  mount(authShell(
    h('h1', { text: 'Choose a new password' }),
    form([newPassword], {
      submit: 'Set password', done: '',
      onSubmit: async (v) => {
        await api('POST', '/v1/auth/reset', { token, password: v.password });
        me = null;
        shell({ links: SIGNED_OUT });
        mount(authShell(h('h1', { text: 'Password changed' }), h('p', null, h('a', { class: 'btn', href: '#/login', text: 'Log in' }))));
      },
    })));
}

async function signedOut(view) {
  shell({ links: SIGNED_OUT, current: `#/${view}` });
  const { signup_mode: mode, plans, billing, mail, providers = [], terms_url: terms, privacy_url: privacy } = await api('GET', '/v1/plans');
  const loginError = new URLSearchParams(location.search).get('login_error');
  if (loginError) history.replaceState(null, '', location.pathname + location.hash);
  const email = { name: 'email', label: 'Email', type: 'email', required: true, autocomplete: 'username' };
  const credentials = (autocomplete) => [email, { ...newPassword, autocomplete }];
  const enter = (path) => async (v) => {
    const res = await api('POST', path, v);
    if (res.check_email) {
      mount(authShell(h('h1', { text: 'Check your inbox' }), h('p', { class: 'lede', text: `We sent a link to ${v.email}. Open it to confirm your address, then log in.` })));
      return;
    }
    me = res;
    location.hash = '#/';
    render();
  };
  if (view === 'forgot') {
    mount(authShell(h('h1', { text: TITLES.forgot }), form([email], {
      submit: 'Send reset link', done: 'If that address has an account, a mail with a link is on its way.',
      onSubmit: (v) => api('POST', '/v1/auth/forgot', v),
    })));
    return;
  }
  const signup = mode === 'closed'
    ? h('p', { class: 'notice', text: 'Sign-ups are closed on this service. If you already have an account, log in.' })
    : [
      mode === 'approval' && h('p', { class: 'notice', text: 'New accounts are approved by a person before they can add a site.' }),
      providerButtons(providers, 'Sign up'),
      form(credentials('new-password'), { submit: 'Create account', done: '', onSubmit: enter('/v1/auth/signup') }),
      (terms || privacy) && h('p', { class: 'small' }, 'By creating an account you accept the ',
        terms && h('a', { href: terms, text: 'terms' }), terms && privacy && ' and the ',
        privacy && h('a', { href: privacy, text: 'privacy policy' }), '.'),
    ];
  const heading = [
    h('h1', { text: TITLES[view] }),
    h('p', { class: 'lede', text: 'Add one tag to your pages. Visitors press play and hear the article; podcast apps get a feed.' }),
  ];
  mount(
    view === 'signup'
      ? [
          authShell([...heading, signup]),
          h('section', null,
            h('p', { class: 'eyebrow rule', text: 'Compare plans' }),
            planTable(plans, billing)),
        ]
      : authShell([...heading,
        loginError && h('p', { class: 'notice', role: 'alert', text: loginError }), providerButtons(providers, 'Log in'),
        form(credentials('current-password'), { submit: 'Log in', done: '', onSubmit: enter('/v1/auth/login') }),
        mail && h('p', { class: 'small' }, h('a', { href: '#/forgot', text: 'Forgot your password?' }))]));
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
    me.needs_email_verification && verifyNotice(),
    billingBanner(me.billing),
    plan.max_sites > 0 && me.site_count > plan.max_sites && h('p', { class: 'notice', text: 'You have more sites than your plan allows. They keep working, but you cannot add another.' }),
    h('p', { class: 'eyebrow rule', text: 'Plan & usage' }),
    h('div', { class: 'cards' },
      card('Plan', plan.name, plan.price_label && h('div', { class: 'small muted', text: plan.price_label })),
      card('Characters this month', num(used), h('div', { class: 'small muted', text: `of ${cap(plan.chars_per_month)}` }), meter),
      card('Sites', num(me.site_count), h('div', { class: 'small muted', text: `of ${cap(plan.max_sites)}` })),
      card('Audio stored', size(me.stored_bytes)),
      card('Voice engines', plan.engines.length ? plan.engines.join(', ') : 'All')),
    h('p', { class: 'eyebrow rule', text: 'Your sites' }),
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
    h('p', { class: 'eyebrow rule', text: 'Add a site' }),
    me.status !== 'active' ? h('p', { class: 'notice', text: NOTICES[me.status] })
      : me.needs_email_verification ? verifyNotice() : form([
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

async function sitePage(id, tab, setting) {
  const entry = cache.get(id) || { site: null, engines: null };
  const secret = fresh && fresh.id === id ? fresh.secret : null;
  if (!secret) fresh = null;
  const view = siteView({
    api, base: `/v1/me/sites/${id}`, site: entry.site, tab, setting, engines: entry.engines || [], operator: false,
    link: (t) => `#/sites/${id}/${t}`,
    setSite: (site) => { if (!applying) saves++; cache.set(id, { ...(cache.get(id) || { engines: [] }), site }); },
    afterDelete: () => { cache.delete(id); shellFor = null; shellView = null; location.hash = '#/sites'; },
  });
  shellFor = id;
  shellView = view;
  mount(
    secret && secretPanel(secret),
    h('p', { class: 'small' }, h('a', { href: '#/sites', text: '← All sites' })),
    view.root);
  if (entry.site && entry.engines) return revalidate(id);
  const [site, engines] = await Promise.all([api('GET', `/v1/me/sites/${id}`), api('GET', '/v1/me/engines')]);
  cache.set(id, { site, engines });
  if (shellFor !== id) return;
  view.setEngines(engines);
  view.setSite(site);
  revalidate(id);
}

function revalidate(id) {
  const mark = saves;
  api('GET', `/v1/me/sites/${id}`).then((site) => {
    if (saves !== mark) return; // a save landed while this was in flight; its response is stale
    const entry = cache.get(id);
    const changed = !entry || JSON.stringify(entry.site) !== JSON.stringify(site);
    cache.set(id, { ...(entry || { engines: [] }), site });
    if (shellFor !== id || !shellView) return;
    applying = true;
    try { shellView.setSite(site); } finally { applying = false; }
    if (changed && !shellView.isDirty()) shellView.rerender();
  }).catch((err) => { if (err.status === 401) { shellFor = null; shellView = null; render(); } });
}

async function billingPage(opts = {}) {
  let billing, plans;
  try {
    [billing, plans] = await Promise.all([
      api('GET', '/v1/me/billing' + (opts.reconcile ? '?reconcile=1' : '')),
      api('GET', '/v1/plans'),
    ]);
  } catch (err) {
    if (err.status === 404) return location.hash = '#/';
    throw err;
  }
  mount(
    h('h1', { text: 'Billing' }),
    billingView({
      billing, plans: plans.plans, billingOn: plans.billing, me, api,
      refresh: async () => { me = null; await render(); },
    }));
  if (billing.status === 'pending_auth') every(2000, () => render().catch(() => {}));
}

function accountPage() {
  const { plan } = me;
  mount(
    h('h1', { text: 'Account' }),
    h('p', { class: 'lede', text: me.email }),
    h('div', { class: 'account-layout' },
      sectionNav([
        ['account-summary', 'Account'],
        ['account-security', me.has_password ? 'Password' : 'Set a password'],
        ['account-danger', 'Delete account'],
      ]),
      h('div', { class: 'account-main' },
        h('section', { id: 'account-summary' },
          h('p', { class: 'eyebrow rule', text: 'Account' }),
          h('div', { class: 'cards' },
            card('Email', me.email),
            card('Status', me.status.slice(0, 1).toUpperCase() + me.status.slice(1)),
            card('Plan', plan.name,
              plan.price_label && h('div', { class: 'small muted', text: plan.price_label }),
              me.billing?.on && h('p', { class: 'small' }, h('a', { href: '#/billing', text: 'View billing' }))),
            card('Email verification', me.needs_email_verification ? 'Not confirmed' : 'Confirmed')),
          me.needs_email_verification && verifyNotice()),
        h('section', { id: 'account-security' },
          h('p', { class: 'eyebrow rule', text: me.has_password ? 'Change password' : 'Set a password' }),
          !me.has_password && h('p', { class: 'small', text: 'You sign in with Google or GitHub. A password lets you log in with your email too.' }),
          form([
            me.has_password && { name: 'current_password', label: 'Current password', type: 'password', required: true, autocomplete: 'current-password' },
            { name: 'new_password', label: 'New password', type: 'password', required: true, minLength: 10, maxLength: 72, autocomplete: 'new-password', hint: '10 to 72 characters. Other devices are logged out.' },
          ].filter(Boolean), {
            submit: me.has_password ? 'Change password' : 'Set password', done: 'Password saved', save: true,
            onSubmit: async (v, el) => { await api('PATCH', '/v1/me', { current_password: '', ...v }); me.has_password = true; el.reset(); },
          })),
        h('section', { id: 'account-danger', class: 'danger-zone' },
          h('p', { class: 'eyebrow rule', text: 'Delete account' }),
          h('p', { class: 'lede', text: 'Deletes your account, every site, their audio and their podcast feeds.' }),
          form([me.has_password && { name: 'password', label: 'Password', type: 'password', required: true, autocomplete: 'current-password' }].filter(Boolean), {
            submit: 'Delete my account', kind: 'danger', done: '',
            onSubmit: async (v) => {
              const ok = await dialog({
                title: 'Delete your account and all its sites?', body: 'This cannot be undone.',
                typeToConfirm: me.email, confirm: 'Delete my account', danger: true,
              });
              if (!ok) return;
              await api('DELETE', '/v1/me', v);
              me = null;
              location.hash = '#/signup';
              render();
            },
          })))));
}

async function logout() {
  await api('POST', '/v1/auth/logout').catch(() => {});
  me = null;
  location.hash = '#/login';
  render();
}

async function render(opts) {
  const [page = '', id, tab, setting] = route(location.hash);
  if (page === 'sites' && id && shellFor === id) {
    shellView.show(tab, setting);
    revalidate(id);
    return;
  }
  stopPolling();
  if (page !== 'sites' || !id) {
    shellFor = null;
    shellView = null;
  }
  if (shellFor !== id) docsLinks(null); // leaving a site page: no stale Docs links on other forms
  try {
    me = await api('GET', '/v1/me').catch((err) => { if (err.status === 401) return null; throw err; });
    if (!me && page !== 'verify' && page !== 'reset') return await signedOut(TITLES[page] ? page : 'login');
    const current = page === 'sites' || page === 'account' || page === 'billing' ? `#/${page}` : '#/';
    if (me) shell({ links: [
      ['#/', 'Overview'], ['#/sites', 'Sites'],
      ...(me.billing && me.billing.on ? [['#/billing', 'Billing']] : []),
      ['#/account', 'Account'],
    ], current, onLogout: logout });
    else shell({ links: SIGNED_OUT });
    if (page === 'verify') return await verifyPage(id);
    if (page === 'reset') return resetPage(id);
    if (page === 'sites' && id) return await sitePage(id, tab, setting);
    if (page === 'account') return accountPage();
    if (page === 'billing' && me.billing && me.billing.on) return await billingPage(opts);
    const sites = await api('GET', '/v1/me/sites');
    return page === 'sites' ? sitesPage(sites) : overview(sites);
  } catch (err) {
    shellFor = null;
    shellView = null;
    mount(h('h1', { text: 'Something went wrong' }), h('p', { role: 'alert', text: sentence(err.message) }),
      h('p', null, action('Try again', render, 'quiet')));
  }
}

addEventListener('hashchange', render);
if (!(await handleBillingReturn({ render }))) render();
