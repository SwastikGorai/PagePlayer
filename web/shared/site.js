import { action, chip, codeblock, confirmTyped, every, form, h, snippet, stopPolling, table, when } from './ui.js';

export const TABS = [
  ['install', 'Install'], ['voice', 'Voice'], ['content', 'Content'], ['feed', 'Feed'], ['activity', 'Activity'], ['danger', 'Danger zone'],
];

export function secretPanel(secret) {
  return h('div', { class: 'secret' },
    h('h3', { text: 'Site secret' }),
    h('p', { class: 'small', text: 'Your publishing system sends this to the publish hook. It is not shown again, so copy it now.' }),
    codeblock(secret));
}

function install(ctx) {
  const { api, base, site, operator, reload } = ctx;
  const claimed = [...site.domains, ...site.pending_domains];
  const pending = site.pending_domains.map((domain) => h('div', null,
    h('h3', { text: domain }),
    form([{ name: 'url', label: 'A page on this domain that has the badge', type: 'url', value: `https://${domain}/`, required: true }], {
      submit: 'Check my page', done: 'Verified',
      onSubmit: async (v) => { await api('POST', `${base}/verify-domain`, v); reload(); },
    })));
  return [
    h('h2', { text: 'Badge' }),
    h('p', { class: 'lede', text: 'Paste this tag into the HTML of every article page, where the play button should appear.' }),
    codeblock(snippet(location.origin, site.site_key)),
    h('h2', { text: 'Domains' }),
    table(['Domain', 'State'], claimed.map((d) => [d, site.domains.includes(d) ? chip('verified', 'ok') : chip('not verified', 'warn')])),
    pending.length > 0 && !operator && h('p', { class: 'lede', text: 'Audio is made only for verified domains. Put the badge on a page of the domain, then check it here.' }),
    !operator && pending,
    h('h2', { text: 'Change domains' }),
    form([{
      name: 'domains', label: 'Domains, one per line', type: 'lines', value: claimed,
      hint: operator ? 'Bare hostnames such as blog.example.com.' : 'A new domain must be verified. A domain you remove must be verified again if you add it back.',
    }], { onSubmit: async (v) => { await api('PATCH', base, v); reload(); } }),
    h('h2', { text: 'Publish hook' }),
    h('p', { class: 'lede', text: 'Optional. Call this when an article is published or edited, with the site secret as the Bearer token, so audio is ready before the first visitor.' }),
    codeblock(`curl -X POST ${location.origin}/v1/sites/${site.id}/revalidate \\\n  -H "Authorization: Bearer $SITE_SECRET" -H "Content-Type: application/json" \\\n  -d '{"url":"https://${claimed[0] || 'example.com'}/your-article"}'`),
  ];
}

function voice(ctx) {
  const { api, base, site, engines, reload } = ctx;
  const names = engines.map((e) => e.engine);
  const current = engines.find((e) => e.engine === site.engine);
  const voices = current ? current.voices : [];
  const fields = [
    names.length
      ? { name: 'engine', label: 'Engine', options: [...new Set([site.engine, ...names])], value: site.engine }
      : { name: 'engine', label: 'Engine', value: site.engine, required: true },
    voices.length
      ? { name: 'voice', label: 'Voice', options: [['', 'Engine default'], ...voices], value: site.voice, hint: 'The list is for the saved engine. Save an engine change first to see its voices.' }
      : { name: 'voice', label: 'Voice', value: site.voice, hint: 'Leave empty for the engine default.' },
    { name: 'speed', label: 'Speed', type: 'number', value: site.speed, min: 0.25, max: 4, step: 0.05, hint: '1 is normal. Between 0.25 and 4.' },
  ];
  return [
    h('p', { class: 'lede', text: 'Changing the engine, voice or speed makes new audio for every article as it is next requested. That counts toward the character quota.' }),
    form(fields, { onSubmit: async (v) => { await api('PATCH', base, v); reload(); } }),
  ];
}

function content(ctx) {
  const { api, base, site, reload } = ctx;
  const report = h('p', { role: 'status' });
  return [
    form([
      { name: 'content_selector', label: 'Article selector', value: site.content_selector, hint: 'A CSS selector for the article body, such as article .post-body. Leave empty to detect it.' },
      { name: 'exclude_selectors', label: 'Selectors to leave out, one per line', type: 'lines', value: site.exclude_selectors },
      { name: 'sitemap_url', label: 'Sitemap address', value: site.sitemap_url, hint: 'On a verified domain. Used to prepare audio before visitors arrive.' },
    ], { onSubmit: async (v) => { await api('PATCH', base, v); reload(); } }),
    h('h2', { text: 'Prepare audio ahead' }),
    h('p', { class: 'lede', text: 'Reads the sitemap now and queues every new or changed article at low priority.' }),
    action('Read the sitemap now', async () => {
      const r = await api('POST', `${base}/prewarm`);
      report.textContent = `Queued ${r.queued} articles. Estimated time: about ${r.estimated_minutes} minutes.`;
    }, 'quiet'),
    report,
  ];
}

function feed(ctx) {
  const { api, base, site, reload } = ctx;
  const url = `${location.origin}/feed/${site.slug}.xml`;
  return [
    h('p', { class: 'lede' }, 'Podcast apps subscribe to ', h('a', { href: url, text: url }), '.'),
    form([
      { name: 'feed_title', label: 'Title', value: site.feed_title, maxLength: 255 },
      { name: 'feed_description', label: 'Description', value: site.feed_description },
      { name: 'feed_author', label: 'Author', value: site.feed_author },
      { name: 'feed_image_url', label: 'Artwork address', value: site.feed_image_url, hint: 'A square JPEG or PNG, 1400 to 3000 pixels on each side.' },
      { name: 'feed_category', label: 'Category', value: site.feed_category, maxLength: 100 },
      { name: 'feed_owner_email', label: 'Owner email', type: 'email', value: site.feed_owner_email },
      { name: 'feed_explicit', label: 'Contains explicit content', type: 'checkbox', value: site.feed_explicit },
    ], { onSubmit: async (v) => { await api('PATCH', base, v); reload(); } }),
  ];
}

function activity(ctx) {
  const { api, base } = ctx;
  const box = h('div', null, h('p', { class: 'muted', text: 'Loading…' }));
  const jobKind = { done: 'ok', failed: 'warn' };
  const load = async () => {
    const [jobs, posts] = await Promise.all([api('GET', `${base}/jobs`), api('GET', `${base}/posts`)]);
    box.replaceChildren(
      h('h2', { text: 'Articles' }),
      table(['Article', 'State', 'In the feed'], posts.map((p) => [
        h('a', { href: p.url, text: p.title || p.url, rel: 'noreferrer' }),
        [chip(p.current_revision_id ? 'has audio' : p.status, p.current_revision_id ? 'ok' : ''), p.reject_reason && h('div', { class: 'small muted', text: p.reject_reason })],
        h('input', {
          type: 'checkbox', checked: p.in_feed, 'aria-label': `Include ${p.title || p.url} in the feed`,
          onchange: (event) => api('PATCH', `${base}/posts/${p.id}`, { in_feed: event.target.checked }).catch((err) => { window.alert(err.message); load(); }),
        }),
      ]), 'No articles yet. They appear when a visitor presses the badge.'),
      h('h2', { text: 'Recent jobs' }),
      table(['Started', 'Kind', 'State', 'Detail'], jobs.map((j) => [when(j.created_at), j.kind, chip(j.status, jobKind[j.status]), j.error || ''])));
    if (jobs.some((j) => j.status === 'queued' || j.status === 'running')) every(5000, load);
    else stopPolling();
  };
  load().catch((err) => box.replaceChildren(h('p', { role: 'alert', text: err.message })));
  return [box];
}

function danger(ctx) {
  const { api, base, site, operator, reload, afterDelete } = ctx;
  const shown = h('div');
  return [
    operator && [
      h('h2', { text: 'Operator limits' }),
      form([
        { name: 'status', label: 'State', options: ['active', 'suspended'], value: site.status },
        { name: 'quota_chars_per_day', label: 'Characters per day', type: 'number', value: site.quota_chars_per_day, min: 0, hint: '0 means no daily cap.' },
        { name: 'max_new_posts_per_day', label: 'New posts per day', type: 'number', value: site.max_new_posts_per_day, min: 0, hint: '0 uses the default. Applies to sites that belong to no account; an account’s plan sets it otherwise.' },
      ], { onSubmit: async (v) => { await api('PATCH', base, v); reload(); } }),
    ],
    h('h2', { text: 'Keys' }),
    h('p', { class: 'lede', text: 'Makes a new site key and a new site secret. The badge tag on your pages and your publish hook stop working until you update them.' }),
    action('Make new keys', async () => {
      if (!confirmTyped(site.slug, `Make new keys for ${site.name}?`)) return;
      const rotated = await api('POST', `${base}/rotate-keys`);
      shown.replaceChildren(h('p', null, 'New site key: ', h('code', { text: rotated.site_key })), secretPanel(rotated.secret));
    }, 'danger'),
    shown,
    h('h2', { text: 'Delete this site' }),
    h('p', { class: 'lede', text: 'Deletes the site, its audio, its articles and its podcast feed.' }),
    action('Delete site', async () => {
      if (!confirmTyped(site.slug, `Delete ${site.name}?`)) return;
      await api('DELETE', base);
      afterDelete();
    }, 'danger'),
  ];
}

const VIEWS = { install, voice, content, feed, activity, danger };

export function siteView(ctx) {
  const tab = VIEWS[ctx.tab] ? ctx.tab : 'install';
  if (tab !== 'activity') stopPolling();
  const state = ctx.site.domains.length ? chip(ctx.site.status, ctx.site.status === 'active' ? 'ok' : 'warn') : chip('no verified domain', 'warn');
  return [
    h('h1', { text: ctx.site.name }),
    h('p', { class: 'row muted' }, h('code', { text: ctx.site.slug }), state, ctx.site.account_email && h('span', { text: ctx.site.account_email })),
    h('nav', { class: 'tabs', 'aria-label': 'Site sections' },
      TABS.map(([id, label]) => h('a', { href: ctx.link(id), text: label, 'aria-current': id === tab ? 'page' : null }))),
    VIEWS[tab](ctx),
  ];
}
