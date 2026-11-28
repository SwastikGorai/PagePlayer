import { codeblock, fieldError, form, h, helpTrigger } from './ui.js';
import { setting } from './settings.js';
import CATEGORIES from './podcast-categories.json' with { type: 'json' };

const EMAIL = /^[^\s@,]+@[^\s@,]+\.[^\s@,]+$/;
const LANGUAGE = /^[a-z]{2,3}(-[a-z0-9]{2,8})?$/;
const CATEGORY_OPTIONS = [['', 'None'], ...Object.entries(CATEGORIES).flatMap(([parent, subs]) =>
  [parent, ...subs.map((sub) => `${parent} > ${sub}`)])];

const httpURL = (v) => {
  if (!v) return '';
  try { return /^https?:$/.test(new URL(v).protocol) ? '' : 'Use an http or https address.'; }
  catch { return 'Use an http or https address.'; }
};

const artworkURL = (v) => httpURL(v) || (!v || /\.(jpe?g|png)$/i.test(new URL(v).pathname) ? '' : 'The address must end in .jpg, .jpeg or .png.');

export function missingForDirectories(site) {
  return [
    !site.feed_image_url && 'artwork',
    !site.feed_category && 'a category',
    !site.feed_owner_email && 'an owner email',
  ].filter(Boolean);
}

function readyNote(site) {
  const gaps = missingForDirectories(site);
  if (!gaps.length) return '';
  return h('div', { class: 'callout warn' },
    h('p', { class: 'callout-title', text: 'Not ready for Apple Podcasts or Spotify' }),
    h('p', { text: `Add ${gaps.join(', ')} before you submit the feed.` }));
}

const MAX_ARTWORK = 5 * 1024 * 1024;

function showPreview(ctx, onUpload) {
  const art = h('div', { class: 'show-art' });
  const status = h('p', { class: 'show-upload-status small', role: 'status' });
  const picker = h('input', { type: 'file', accept: 'image/png,image/jpeg', hidden: true, onchange: () => upload(picker.files[0]) });
  const button = h('button', {
    class: 'show-art-edit', type: 'button', 'aria-label': 'Change artwork',
    title: 'Change artwork: a square JPEG or PNG, 1400 to 3000 pixels', onclick: () => picker.click(),
  });
  button.innerHTML = '<span class="show-art-pencil"><svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true"><path d="M11.5 1.8l2.7 2.7-8.4 8.4-3.4.7.7-3.4z" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"/></svg></span>';
  const artBox = h('div', { class: 'show-art-wrap' }, art, button, picker);
  const upload = async (file) => {
    picker.value = '';
    if (!file) return;
    if (!/^image\/(png|jpeg)$/.test(file.type)) { status.textContent = 'Use a JPEG or PNG image.'; return; }
    if (file.size > MAX_ARTWORK) { status.textContent = 'The image must be at most 5 MB.'; return; }
    button.disabled = true;
    artBox.classList.add('busy');
    status.textContent = 'Uploading…';
    try {
      onUpload(await ctx.api('PUT', `${ctx.base}/artwork`, file));
      status.textContent = 'Artwork saved';
    } catch (err) {
      status.textContent = String(err.message).replace(/^feed_image_url (is|must)/, 'The image $1');
    } finally {
      button.disabled = false;
      artBox.classList.remove('busy');
    }
  };
  artBox.addEventListener('dragover', (event) => { event.preventDefault(); artBox.classList.add('drop'); });
  artBox.addEventListener('dragleave', () => artBox.classList.remove('drop'));
  artBox.addEventListener('drop', (event) => { event.preventDefault(); artBox.classList.remove('drop'); upload(event.dataTransfer.files[0]); });
  const title = h('p', { class: 'show-title' });
  const author = h('p', { class: 'show-author' });
  const meta = h('p', { class: 'show-meta' });
  const about = h('p', { class: 'show-about' });
  const episodes = h('ol', { class: 'show-episodes' }, h('li', { class: 'muted small', text: 'Loading episodes…' }));
  const el = h('aside', { class: 'show-preview', 'aria-label': 'How podcast apps show the feed' },
    h('p', { class: 'label', text: 'Preview' }),
    h('div', { class: 'show-card' },
      h('div', { class: 'show-head' }, artBox, h('div', { class: 'show-id' }, title, author, meta)),
      status,
      about,
      h('p', { class: 'label', text: 'Latest episodes' }),
      episodes));

  let artURL = null;
  const update = (v) => {
    const name = v.feed_title || ctx.site.name;
    title.textContent = name;
    author.textContent = v.feed_author || v.feed_owner_name || '';
    author.hidden = !author.textContent;
    meta.replaceChildren(
      v.feed_category ? v.feed_category.replace(' > ', ' · ') : h('span', { class: 'show-missing', text: 'No category' }),
      v.feed_explicit ? h('span', { class: 'show-e', title: 'Explicit', text: 'E' }) : '');
    about.textContent = v.feed_description || `Audio versions of articles from ${ctx.site.name}, narrated by AI.`;
    const url = artworkURL(v.feed_image_url) ? '' : v.feed_image_url;
    if (url === artURL) return;
    artURL = url;
    const fallback = () => art.replaceChildren(h('span', { class: 'show-initial', 'aria-hidden': 'true', text: name.trim().charAt(0).toUpperCase() }));
    if (!url) { fallback(); return; }
    art.replaceChildren(h('img', { src: url, alt: '', loading: 'lazy', decoding: 'async', referrerpolicy: 'no-referrer', onerror: fallback }));
  };

  ctx.api('GET', `${ctx.base}/posts`).then((posts) => {
    const ready = posts.filter((p) => p.in_feed && p.current_revision_id).slice(0, 3);
    episodes.replaceChildren(...(ready.length ? ready.map((p) => h('li', null,
      h('span', { class: 'show-play', 'aria-hidden': 'true' }),
      h('span', { class: 'show-ep' },
        h('span', { class: 'show-ep-title', text: p.title || p.url }),
        h('span', { class: 'show-ep-date', text: new Date(p.published_at || p.created_at).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' }) }))))
      : [h('li', { class: 'muted small', text: 'No episodes yet. Articles appear here once their audio is ready.' })]));
  }).catch(() => episodes.replaceChildren(h('li', { class: 'muted small', text: 'Episodes could not be loaded.' })));

  return { el, update };
}

export function feed(ctx) {
  const { site } = ctx;
  let saved = site;
  const counters = [];
  const counted = (name, label, limit) => (input, message) => {
    const counter = h('small', { text: `${input.value.length} / ${limit}` });
    const sync = () => { counter.textContent = `${input.value.length} / ${limit}`; };
    input.addEventListener('input', sync);
    counters.push(sync);
    return h('label', { class: 'field' },
      h('span', null, label, helpTrigger(name, label)),
      input, counter, message);
  };
  const readiness = h('div', { class: 'feed-ready', 'aria-live': 'polite' }, readyNote(saved));
  const el = form([
    setting('feed_title', { value: saved.feed_title, render: counted('feed_title', 'Title', 255) }),
    setting('feed_description', { value: saved.feed_description, multiline: true, render: counted('feed_description', 'Description', 4000) }),
    setting('feed_author', { value: saved.feed_author }),
    setting('feed_image_url', { value: saved.feed_image_url, validate: artworkURL }),
    setting('feed_category', { value: CATEGORY_OPTIONS.some(([v]) => v === saved.feed_category) ? saved.feed_category : '', options: CATEGORY_OPTIONS }),
    setting('feed_language', { value: saved.feed_language, validate: (v) => !v || LANGUAGE.test(v) ? '' : 'Use a lowercase code such as en or en-us.' }),
    setting('feed_owner_name', { value: saved.feed_owner_name }),
    setting('feed_owner_email', { type: 'email', value: saved.feed_owner_email, validate: (v) => !v || EMAIL.test(v) ? '' : 'Use a plain address, such as name@example.com.' }),
    setting('feed_copyright', { value: saved.feed_copyright }),
    setting('feed_explicit', { type: 'checkbox', value: saved.feed_explicit }),
    setting('feed_block', { type: 'checkbox', value: saved.feed_block }),
    setting('feed_new_url', { value: saved.feed_new_url, validate: httpURL }),
  ], {
    save: true,
    busy: (v) => (v.feed_image_url !== saved.feed_image_url ? 'Checking artwork…' : undefined),
    onSubmit: async (v) => {
      let updated;
      try {
        updated = await ctx.save(v);
      } catch (err) {
        if (!String(err.message).startsWith('feed_image_url')) throw err;
        throw fieldError(err, 'feed_image_url');
      }
      saved = updated;
      readiness.replaceChildren(readyNote(saved));
      ctx.announce('Saved');
    },
  });
  el.classList.add('feed-form');
  const preview = showPreview(ctx, (updated) => {
    saved = updated;
    el.elements.feed_image_url.value = updated.feed_image_url;
    readiness.replaceChildren(readyNote(saved));
    ctx.setSite(updated);
    sync();
  });
  const sync = () => {
    const v = {};
    for (const input of el.elements) if (input.name) v[input.name] = input.type === 'checkbox' ? input.checked : input.value;
    preview.update(v);
  }
  el.addEventListener('input', sync);
  el.addEventListener('change', sync);
  sync();
  return h('div', { class: 'view' },
    h('p', { class: 'lede', text: 'Podcast apps subscribe to this address.' }),
    h('div', { id: 'a-feed-address' }, codeblock(`${location.origin}/feed/${site.slug}.xml`)),
    readiness,
    h('div', { class: 'feed-layout' }, el, preview.el));
}
