import { action, chip, h, notify, sentence, table, when } from './ui.js';

export function activity(ctx) {
  const { api, base } = ctx;
  const jobKind = { done: 'ok', failed: 'warn' };
  const skeleton = () => h('div', { class: 'table-skeleton', 'aria-hidden': 'true' },
    h('div', { class: 'bone' }), h('div', { class: 'bone' }), h('div', { class: 'bone' }));
  const box = h('div', { class: 'view' }, h('p', { class: 'eyebrow rule', text: 'Articles' }), skeleton(), h('p', { class: 'eyebrow rule', text: 'Recent jobs' }), skeleton());
  let timer = 0;
  let lastKey = null;
  let loaded = false;

  const stop = () => clearTimeout(timer);
  ctx.onLeave(stop);
  const schedule = () => { timer = setTimeout(tick, 5000); };

  const focusName = () => {
    const el = document.activeElement;
    return el && box.contains(el) ? el.getAttribute('aria-label') || el.textContent : null;
  };
  const refocus = (name) => {
    if (!name) return;
    const el = [...box.querySelectorAll('a, input, button')].find((n) => (n.getAttribute('aria-label') || n.textContent) === name);
    if (el) el.focus({ preventScroll: true });
  };

  const postsSection = (posts) => {
    if (!posts.length) {
      const verified = ctx.site.domains.length > 0;
      return [h('p', { class: 'eyebrow rule', text: 'Articles' }), h('div', { class: 'empty' },
        h('p', { class: 'empty-title', text: 'No articles yet' }),
        h('p', null,
          verified ? 'They appear when a visitor presses the badge on one of your pages. ' : 'Verify a domain first. Audio is made only for verified domains. ',
          h('a', { href: ctx.link(verified ? 'content' : 'install'), text: verified ? 'Check how your articles are read' : 'Verify a domain' })))];
    }
    return [h('p', { class: 'eyebrow rule', text: 'Articles' }), table(['Article', 'State', 'In the feed', 'Audio'], posts.map((p) => {
      const refresh = action('Refresh audio', () => api('POST', `${base}/revalidate`, { url: p.url })
        .then(() => { notify('Checking the article for changes — new audio appears here once it is ready.'); reload(); }));
      refresh.setAttribute('aria-label', `Refresh audio for ${p.title || p.url}`);
      return [
        h('a', { href: p.url, text: p.title || p.url, rel: 'noreferrer' }),
        [chip(p.current_revision_id ? 'has audio' : p.status, p.current_revision_id ? 'ok' : ''), p.reject_reason && h('div', { class: 'small muted', text: p.reject_reason })],
        h('input', {
          type: 'checkbox', checked: p.in_feed, 'aria-label': `Include ${p.title || p.url} in the feed`,
          onchange: (event) => api('PATCH', `${base}/posts/${p.id}`, { in_feed: event.target.checked })
            .catch((err) => { notify(err.message, 'error'); reload(); }),
        }),
        refresh,
      ];
    }), 'No articles yet.')];
  };

  const jobsSection = (jobs) => jobs.length
    ? [h('p', { class: 'eyebrow rule', text: 'Recent jobs' }), table(['Started', 'Kind', 'State', 'Detail'], jobs.map((j) => [when(j.created_at), j.kind, chip(j.status, jobKind[j.status]), j.error || '']))]
    : [];

  const draw = (jobs, posts) => {
    const name = focusName();
    box.replaceChildren(...postsSection(posts), ...jobsSection(jobs));
    refocus(name);
  };

  const tick = async () => {
    if (document.hidden) return schedule();
    let jobs, posts;
    try {
      [jobs, posts] = await Promise.all([api('GET', `${base}/jobs`), api('GET', `${base}/posts`)]);
    } catch (err) {
      if (!loaded) box.replaceChildren(h('p', { role: 'alert', text: sentence(err.message) }));
      return schedule();
    }
    loaded = true;
    const key = JSON.stringify([jobs, posts]);
    if (key !== lastKey) { lastKey = key; draw(jobs, posts); }
    if (jobs.some((j) => j.status === 'queued' || j.status === 'running')) schedule();
    else stop();
  };

  const reload = () => { clearTimeout(timer); tick(); };
  tick();
  return box;
}
