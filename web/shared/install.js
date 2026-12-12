import { chip, codeblock, disclosure, fieldError, form, h, snippet, table } from './ui.js';
import { drawCheck, flash, reduced } from './motion.js';
import { setting } from './settings.js';

const OUT = 'cubic-bezier(.23, 1, .32, 1)'; // the value of --ease-out; WAAPI cannot resolve var()

const checkSvg = () => {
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
};

export function install(ctx) {
  const { api, base, operator } = ctx;
  let site = ctx.site;
  let celebrated = false;
  let urlSeq = 0;
  const blocks = new Map();
  const tableSlot = h('div');
  const blocksSlot = h('div');
  const calloutSlot = h('div');

  // block: 'center': the sticky 60px header and ~54px tab bar would hide the top of a 'start'-aligned target;
  // both targets are short (badge snippet ~90px, verify block ~170px), so centring keeps them clear of the bars.
  const scroll = (el) => el.scrollIntoView({ block: 'center', behavior: reduced() ? 'auto' : 'smooth' });
  const gotoBadge = (event) => {
    event.preventDefault();
    const el = document.getElementById('a-badge');
    if (!el) return;
    scroll(el);
    flash(el);
  };
  const gotoBlock = (domain) => {
    const block = blocks.get(domain);
    if (!block) return;
    scroll(block);
    const input = block.querySelector('input');
    if (input) input.focus({ preventScroll: true });
  };

  const drawTable = () => {
    const claimed = [...site.domains, ...site.pending_domains];
    const withAction = site.pending_domains.length > 0;
    const rows = claimed.map((d) => {
      const verified = site.domains.includes(d);
      const cells = [d, verified ? chip('verified', 'ok') : chip('not verified', 'warn')];
      if (withAction) cells.push(verified ? null
        : h('button', { class: 'btn quiet slim', type: 'button', text: 'Verify', onclick: () => gotoBlock(d) }));
      return cells;
    });
    return table(withAction ? ['Domain', 'State', 'Action'] : ['Domain', 'State'], rows);
  };

  const showCallout = () => {
    if (celebrated) return;
    celebrated = true;
    const el = h('div', { class: 'callout' },
      h('h3', { class: 'callout-title', text: 'Next: check how your articles are read' }),
      h('p', null, 'Open the Content tab to see exactly which text is read and to pick the article on the page.'),
      h('a', { class: 'callout-link', href: ctx.link('content'), text: 'Open Content' }));
    calloutSlot.replaceChildren(el);
    el.animate(reduced() ? { opacity: [0, 1] } : { opacity: [0, 1], transform: ['translateY(8px)', 'none'] },
      reduced() ? { duration: 160, easing: 'ease-out' } : { duration: 280, delay: 240, fill: 'backwards', easing: OUT });
  };

  const collapse = (el) => {
    const run = () => {
      if (!el.isConnected) return;
      el.style.setProperty('overflow', 'hidden');
      const anim = reduced()
        ? el.animate({ opacity: [1, 0] }, { duration: 160, easing: 'ease-out' })
        : el.animate([{ height: `${el.offsetHeight}px`, opacity: 1 }, { height: '0px', opacity: 0 }], { duration: 200, easing: OUT });
      anim.finished.catch(() => {}).then(() => {
        if (!el.isConnected) return;
        // Removing the form must not strand focus on the body: hand it to the next step.
        if (el.contains(document.activeElement)) calloutSlot.querySelector('.callout-link')?.focus({ preventScroll: true });
        el.remove();
      });
    };
    setTimeout(run, 400);
  };

  const drawBlock = (domain) => {
    const fieldId = `verify-url-${++urlSeq}`;
    let extra = null;
    const clearExtra = () => { if (extra) { extra.remove(); extra = null; } };
    const showExtra = () => { // the kit writes the server reason with textContent, so the badge link gets its own element
      clearExtra();
      extra = h('p', { class: 'field-extra' }, h('a', { class: 'eyebrow mark', href: '#a-badge', text: 'Show the badge tag', onclick: gotoBadge }));
      block.append(extra);
    };
    const check = form([{
      name: 'url', label: 'A page on this domain that has the badge', type: 'url', value: `https://${domain}/`, required: true,
      render: (input, message) => {
        input.id = fieldId;
        message.id = `${fieldId}-error`; // several verify forms share this page; the kit's f-url-error would duplicate
        input.addEventListener('input', clearExtra);
        return h('label', { class: 'field', for: fieldId }, h('span', { text: 'A page on this domain that has the badge' }), input, message);
      },
    }], {
      submit: 'Check my page', busy: 'Checking…', done: '',
      onSubmit: async (v) => {
        clearExtra(); // a new check starts
        let updated;
        try {
          updated = await api('POST', `${base}/verify-domain`, v);
        } catch (err) {
          if (String(err.message).startsWith('no <script')) showExtra();
          throw fieldError(err.status === 429 ? Object.assign(new Error('Too many checks in a minute. Wait a moment and try again.'), { status: 429 }) : err, 'url');
        }
        site = updated;
        ctx.setSite(updated);
        const svg = checkSvg();
        // Swap only the intro paragraph; rebuilding the block would disconnect the
        // form and drop the focus the check was started with.
        const done = h('div', { class: 'row verify-done' }, svg, chip('Verified', 'ok'), h('span', { class: 'small', text: `${domain} is verified. Audio is made for pages on it.` }));
        block.replaceChild(done, block.children[1]);
        drawCheck(svg); // the lead; table and callout follow, the form collapses last
        tableSlot.replaceChildren(drawTable());
        showCallout();
        ctx.announce('Verified');
        collapse(check);
      },
    });
    const block = h('div', { class: 'verify' },
      h('h3', { text: domain }),
      h('p', { class: 'small', text: `Put the tag on a page of ${domain}, then check it.` }),
      check);
    blocks.set(domain, block);
    return block;
  };

  const syncBlocks = () => {
    for (const [domain, block] of [...blocks]) if (!site.pending_domains.includes(domain)) { block.remove(); blocks.delete(domain); }
    blocksSlot.replaceChildren(...site.pending_domains.map((d) => blocks.get(d) || drawBlock(d)));
  };

  const claimed = [...site.domains, ...site.pending_domains];
  const domainsForm = form([setting('domains', {
    type: 'lines', value: claimed,
    hint: operator ? 'Bare hostnames such as blog.example.com.' : undefined,
  })], {
    save: true,
    onSubmit: async (v) => {
      try {
        site = await ctx.save(v);
      } catch (err) {
        if (!/domain/i.test(err.message)) throw err;
        throw fieldError(err, 'domains');
      }
      ctx.announce('Saved');
      tableSlot.replaceChildren(drawTable());
      syncBlocks();
    },
  });

  const hook = disclosure('Publish hook',
    h('p', { class: 'lede', text: 'Optional. Call this when an article is published or edited, with the site secret as the Bearer token, so audio is ready before the first visitor.' }),
    codeblock(`curl -X POST ${location.origin}/v1/sites/${site.id}/revalidate \\\n  -H "Authorization: Bearer $SITE_SECRET" -H "Content-Type: application/json" \\\n  -d '{"url":"https://${claimed[0] || 'example.com'}/your-article"}'`));
  hook.id = 'a-publish-hook';

  tableSlot.replaceChildren(drawTable());
  syncBlocks();
  return h('div', { class: 'view' },
    h('p', { class: 'eyebrow rule', text: 'Add the badge' }),
    h('p', { class: 'lede', text: 'Paste this tag into the HTML of every article page, where the play button should appear.' }),
    h('div', { id: 'a-badge' }, codeblock(snippet(location.origin, site.site_key))),
    !operator && h('div', { id: 'a-verify' },
      h('p', { class: 'eyebrow rule', text: 'Verify your domain' }),
      h('p', { class: 'lede', text: 'Audio is made only for verified domains. Put the badge on a page of the domain, then check it here.' }),
      tableSlot, blocksSlot, calloutSlot),
    disclosure('Change domains', domainsForm),
    hook);
}
