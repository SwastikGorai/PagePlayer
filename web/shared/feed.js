import { codeblock, fieldError, form, h } from './ui.js';
import { setting } from './settings.js';

const EMAIL = /^[^\s@,]+@[^\s@,]+\.[^\s@,]+$/;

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
      h('span', null, label, h('a', { class: 'field-docs', href: `${ctx.link('docs')}/${name}`, text: 'Docs' })),
      input, counter, message);
  };
  const el = form([
    setting('feed_title', { value: saved.feed_title, render: counted('feed_title', 'Title', 255) }),
    setting('feed_description', { value: saved.feed_description, multiline: true, render: counted('feed_description', 'Description', 4000) }),
    setting('feed_author', { value: saved.feed_author }),
    setting('feed_image_url', { value: saved.feed_image_url, validate: (v) => {
      if (!v) return '';
      try { return /^https?:$/.test(new URL(v).protocol) ? '' : 'Use an http or https address.'; }
      catch { return 'Use an http or https address.'; }
    } }),
    setting('feed_category', { value: saved.feed_category, render: counted('feed_category', 'Category', 100) }),
    setting('feed_owner_email', { type: 'email', value: saved.feed_owner_email, validate: (v) => !v || EMAIL.test(v) ? '' : 'Use a plain address, such as name@example.com.' }),
    setting('feed_explicit', { type: 'checkbox', value: saved.feed_explicit }),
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
      ctx.announce('Saved');
    },
  });
  return h('div', { class: 'view' },
    h('p', { class: 'lede', text: 'Podcast apps subscribe to this address.' }),
    h('div', { id: 'a-feed-address' }, codeblock(`${location.origin}/feed/${site.slug}.xml`)),
    el);
}
