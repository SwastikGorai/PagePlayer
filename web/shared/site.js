import { chip, codeblock, docsLinks, h } from './ui.js';
import { fadeSwap, flash, reduced } from './motion.js';
import { ACTIONS, anchor, SETTINGS } from './settings.js';
import { install } from './install.js';
import { voice } from './voice.js';
import { content } from './content.js';
import { feed } from './feed.js';
import { activity } from './activity.js';
import { danger } from './danger.js';
import { docs } from './docs.js';

export const TABS = [
  ['install', 'Install'], ['voice', 'Voice'], ['content', 'Content'], ['feed', 'Feed'], ['activity', 'Activity'], ['danger', 'Danger zone'], ['docs', 'Docs'],
];

export function secretPanel(secret) {
  return h('div', { class: 'secret' },
    h('h3', { text: 'Site secret' }),
    h('p', { class: 'small', text: 'Your publishing system sends this to the publish hook. It is not shown again, so copy it now.' }),
    codeblock(secret));
}

const VIEWS = { install, voice, content, feed, activity, danger, docs };

export function siteView(ctx) {
  let site = ctx.site || null;
  let engines = ctx.engines || [];
  let tab = VIEWS[ctx.tab] ? ctx.tab : 'install';
  const leaves = [];

  // Field Docs links point at this site's Docs tab; apps clear them on leave.
  const hasDocs = (name) => Boolean(SETTINGS[name]
    ? !SETTINGS[name].atCreate && (ctx.operator || !SETTINGS[name].operator)
    : ACTIONS[name]);
  docsLinks((name) => (hasDocs(name) ? `${ctx.link('docs')}/${name}` : null));

  const hero = h('div', { class: 'site-hero' });
  const announceEl = h('p', { class: 'announce', role: 'status' });
  const indicator = h('span', { class: 'tab-indicator', 'aria-hidden': 'true' });
  const links = new Map(TABS.map(([id, label]) => [id,
    h('a', { href: ctx.link(id), text: label, 'data-label': label, 'data-tab': id, 'aria-current': id === tab ? 'page' : null })]));
  const nav = h('nav', { class: 'tabs', 'aria-label': 'Site sections' }, [...links.values()], indicator);
  const panel = h('div', { class: 'site-panel' });
  const root = h('div', { class: 'site-shell' }, hero, nav, announceEl, panel);

  let hadDomains = null;
  const drawHero = () => {
    const heroSkeleton = h('div', { class: 'skeleton', 'aria-hidden': 'true' }, h('div', { class: 'bone' }), h('div', { class: 'bone w-half' }));
    const status = site && site.domains.length
      ? chip(site.status, site.status === 'active' ? 'ok' : 'warn')
      : h('a', { class: 'chip warn', href: ctx.link('install'), text: 'no verified domain' });
    const gainedDomain = Boolean(site && site.domains.length) && hadDomains === false;
    hadDomains = site ? site.domains.length > 0 : null;
    hero.replaceChildren(...(site
      ? [
        h('h1', { text: site.name }),
        h('p', { class: 'row muted' },
          h('code', { text: site.slug }),
          status,
          site.account_email && h('span', { text: site.account_email })),
      ]
      : [heroSkeleton]));
    if (gainedDomain && !reduced()) status.animate({ opacity: [0, 1] }, { duration: 200, delay: 120, fill: 'backwards', easing: 'ease-out' });
  };

  // The indicator sits on a 100px base width; --x places it, --sx stretches it.
  const place = (move) => {
    const active = links.get(tab);
    if (!active || !active.isConnected) return;
    const set = () => {
      indicator.style.setProperty('--x', `${active.offsetLeft}px`);
      indicator.style.setProperty('--sx', String(active.offsetWidth / 100));
    };
    if (move) {
      set();
      indicator.classList.add('moved');
      return;
    }
    indicator.classList.remove('moved');
    set();
    void indicator.offsetWidth; // flush, so restoring .moved cannot glide to the new spot
    indicator.classList.add('moved');
  };
  const onResize = () => {
    if (!root.isConnected) return removeEventListener('resize', onResize);
    place(false);
  };
  addEventListener('resize', onResize);
  if (document.fonts) document.fonts.ready.then(() => { if (root.isConnected) place(false); });

  const onScroll = () => {
    if (!root.isConnected) return removeEventListener('scroll', onScroll);
    // The rule appears once the strip sticks; its sticky top reads --masthead-h (60px, 80px on phones).
    nav.classList.toggle('ruled', hero.getBoundingClientRect().bottom < (parseFloat(getComputedStyle(nav).top) || 0));
  };
  addEventListener('scroll', onScroll, { passive: true });
  requestAnimationFrame(() => {
    place(false);
    onScroll();
  });

  let announceTimer = 0;
  const announce = (text) => {
    clearTimeout(announceTimer);
    announceEl.textContent = '';
    announceEl.textContent = text;
    announceEl.classList.add('on');
    announceTimer = setTimeout(() => announceEl.classList.remove('on'), 2500);
  };

  const viewCtx = {
    api: ctx.api,
    base: ctx.base,
    operator: ctx.operator,
    link: ctx.link,
    afterDelete: ctx.afterDelete,
    get site() { return site; },
    get engines() { return engines; },
    save: async (input) => {
      const updated = await ctx.api('PATCH', ctx.base, input);
      site = updated;
      drawHero();
      if (ctx.setSite) ctx.setSite(updated);
      return updated;
    },
    setSite: (updated) => {
      site = updated;
      drawHero();
      if (ctx.setSite) ctx.setSite(updated);
    },
    rerender: () => { for (const fn of leaves.splice(0)) fn(); fadeSwap(panel, () => VIEWS[tab](viewCtx)); },
    announce,
    onLeave: (fn) => leaves.push(fn),
  };

  // Deep link to a setting or action: open its tab and closed disclosures,
  // bring it into view and flash it. Before the site has loaded, wait.
  let pending = null;
  const reveal = (name) => {
    if (!name) return;
    if (!site) {
      pending = name;
      return;
    }
    const ids = [anchor(name), `doc-${name}`].filter(Boolean).map((id) => `#${CSS.escape(id)}`);
    const el = ids.length && panel.querySelector(ids.join(','));
    if (!el) return;
    for (let node = el; node; node = node.parentElement) if (node.tagName === 'DETAILS') node.open = true;
    el.scrollIntoView({ block: 'center', behavior: reduced() ? 'auto' : 'smooth' });
    if (el.tabIndex >= 0) el.focus({ preventScroll: true });
    flash(el);
  };

  const show = (next, setting) => {
    next = VIEWS[next] ? next : 'install';
    if (next === tab) return reveal(setting);
    tab = next;
    for (const [id, a] of links) id === next ? a.setAttribute('aria-current', 'page') : a.removeAttribute('aria-current');
    place(true);
    if (site) {
      for (const fn of leaves.splice(0)) fn();
      fadeSwap(panel, () => VIEWS[tab](viewCtx));
      if (nav.getBoundingClientRect().top < 0) nav.scrollIntoView({ block: 'start', behavior: reduced() ? 'auto' : 'smooth' });
    }
    reveal(setting);
  };

  drawHero();
  if (site) fadeSwap(panel, () => VIEWS[tab](viewCtx));
  else {
    panel.setAttribute('aria-busy', 'true');
    const skeleton = h('div', { class: 'skeleton', 'aria-hidden': 'true' },
      h('div', { class: 'bone w-full' }), h('div', { class: 'bone w-two' }), h('div', { class: 'bone w-three' }), h('div', { class: 'bone w-half' }));
    if (!reduced()) skeleton.animate({ opacity: [0, 1] }, { duration: 160, delay: 150, fill: 'backwards', easing: 'ease-out' });
    panel.append(skeleton);
  }
  reveal(ctx.setting);

  return {
    root,
    show,
    setSite(updated) {
      const first = !site;
      viewCtx.setSite(updated);
      if (first) {
        panel.removeAttribute('aria-busy');
        viewCtx.rerender();
        if (pending) {
          const name = pending;
          pending = null;
          reveal(name);
        }
      }
    },
    setEngines(list) { engines = list || []; },
    isDirty: () => Boolean(panel.querySelector('[data-dirty]')),
    announce,
  };
}
