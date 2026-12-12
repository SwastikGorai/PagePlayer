import { chip, h } from './ui.js';
import { TABS } from './site.js';
import { ACTIONS, allDocs } from './settings.js';

// The six setup steps, in the order a new site should do them. customerOnly
// steps are left out for operators: sites made through the console need no
// verification.
const STEPS = [
  {
    name: 'badge', title: 'Add the badge',
    text: 'Copy the tag on the Install tab into the HTML of every article page, where the play button should appear.',
    chip: (site) => (site.domains.length ? ['done', 'ok'] : ['to do', '']),
  },
  {
    name: 'verify-domain', title: 'Verify your domain', customerOnly: true,
    text: 'Put the badge tag in one page on your domain, then check that page on the Install tab so the server can confirm it is yours.',
    chip: (site) => (site.domains.length && !site.pending_domains.length ? ['done', 'ok'] : ['to do', '']),
  },
  {
    name: 'engine', title: 'Choose a voice',
    text: 'The engine on the Voice tab narrates every article; the saved one is fine to start.',
    chip: (site) => [site.engine, 'ok'],
  },
  {
    name: 'content_selector', title: 'Set the article selector',
    text: 'Check a real article on the Content tab, press “Pick the article” and click its text to pick what gets read; leave it on Automatic and the server finds the article by itself.',
    chip: (site) => (site.content_selector ? ['custom', 'ok'] : ['automatic', '']),
  },
  {
    name: 'sitemap_url', title: 'Prepare audio ahead',
    text: 'Add your sitemap address on the Content tab and press “Read the sitemap now” so new articles are read before anyone presses play.',
    chip: (site) => (site.sitemap_url ? ['on', 'ok'] : ['optional', '']),
  },
  {
    name: 'feed_title', title: 'Publish the feed',
    text: 'The feed already exists; a title, author and artwork on the Feed tab make it present well in podcast apps.',
    chip: (site) => (site.feed_title ? ['ready', 'ok'] : ['optional', '']),
  },
];

const searchOf = (d) => [d.label, d.what, d.how, d.example].filter(Boolean).join(' ').toLowerCase();

export function docs(ctx) {
  const entries = allDocs().filter((d) => !d.operator || ctx.operator);
  const actions = entries.filter((d) => ACTIONS[d.name]).length;
  const open = (d) => h('a', { class: 'btn quiet slim', href: `${ctx.link(d.tab)}/${d.name}`, text: 'Open' });

  const groups = [];
  for (const [id, label] of TABS) {
    const rows = entries.filter((d) => d.tab === id).map((d) => [
      d,
      h('div', { class: 'doc-row', id: `doc-${d.name}` },
        h('div', { class: 'doc-main' },
          h('p', { class: 'doc-label' }, d.label, d.operator && chip('operator')),
          h('p', { class: 'doc-what', text: d.what }),
          h('p', { class: 'doc-how', text: d.how }),
          d.example && h('pre', { class: 'doc-example', text: d.example }),
          d.limit && h('p', { class: 'doc-limit', text: d.limit })),
        !d.atCreate && open(d)),
    ]);
    if (!rows.length) continue;
    const head = h('p', { class: 'eyebrow rule', text: label });
    groups.push({ head, rows, el: h('section', { class: 'doc-group' }, head, rows.map(([, el]) => el)) });
  }

  const steps = [];
  for (const s of STEPS) {
    if (s.customerOnly && ctx.operator) continue;
    const doc = entries.find((d) => d.name === s.name);
    const [text, kind] = s.chip(ctx.site);
    const li = h('li', { class: 'doc-step' },
      h('p', { class: 'doc-step-head' },
        h('span', { class: 'doc-step-num', 'aria-hidden': 'true', text: String(steps.length + 1) }),
        h('strong', { text: s.title }),
        chip(text, kind),
        doc && h('a', { class: 'doc-step-link', href: `${ctx.link(doc.tab)}/${doc.name}`, text: 'Open' })),
      h('p', { class: 'doc-step-text', text: s.text }));
    steps.push([s, doc, li]);
  }

  const input = h('input', { type: 'search', placeholder: 'Search the settings' });
  const stepsHead = h('p', { class: 'eyebrow rule', text: 'Set up your site' });
  const empty = h('div', { class: 'empty', hidden: true },
    h('p', { class: 'empty-title', text: 'Nothing matches' }),
    h('p', { text: '' }));
  const total = `${entries.length - actions} settings, ${actions} actions.`;
  const count = h('p', { class: 'doc-count', text: total });
  const filter = () => {
    const q = input.value.trim().toLowerCase();
    let rowsShown = 0;
    for (const g of groups) {
      let any = false;
      for (const [d, el] of g.rows) {
        const on = !q || searchOf(d).includes(q);
        el.hidden = !on;
        if (on) {
          any = true;
          rowsShown++;
        }
      }
      g.head.hidden = !any;
    }
    let stepsShown = 0;
    for (const [s, doc, li] of steps) {
      const on = !q || [s.title, s.text, doc && searchOf(doc)].filter(Boolean).join(' ').toLowerCase().includes(q);
      li.hidden = !on;
      if (on) stepsShown++;
    }
    stepsHead.hidden = !stepsShown;
    count.textContent = q ? `${rowsShown} of ${entries.length} match.` : total;
    empty.hidden = rowsShown + stepsShown > 0;
    empty.lastElementChild.textContent = `No setting or step matches “${input.value.trim()}”.`;
  };
  input.addEventListener('input', filter);

  return h('div', { class: 'view docs' },
    h('p', { class: 'lede', text: 'Every setting of the dashboard, what it does and how to choose it. Open takes you to the control.' }),
    h('label', { class: 'field doc-search' }, h('span', { text: 'Search' }), input),
    count,
    stepsHead,
    h('ol', { class: 'doc-steps' }, steps.map(([, , li]) => li)),
    groups.map((g) => g.el),
    empty);
}
