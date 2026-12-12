import { action, dialog, form, h } from './ui.js';
import { setting } from './settings.js';
import { secretPanel } from './site.js';

const rotateKeys = (ctx, shown) => {
  const { api, base, site } = ctx;
  const el = action('Make new keys', async () => {
    const ok = await dialog({
      title: `Make new keys for ${site.name}?`, body: 'This cannot be undone.',
      typeToConfirm: site.slug, confirm: 'Make new keys', danger: true,
    });
    if (!ok) return;
    const rotated = await api('POST', `${base}/rotate-keys`);
    ctx.setSite(rotated);
    shown.replaceChildren(h('p', null, 'New site key: ', h('code', { text: rotated.site_key })), secretPanel(rotated.secret));
  }, 'danger');
  el.id = 'a-rotate-keys';
  return el;
};

const deleteSite = (ctx) => {
  const { api, base, site } = ctx;
  const el = action('Delete site', async () => {
    const ok = await dialog({
      title: `Delete ${site.name}?`, body: 'This cannot be undone.',
      typeToConfirm: site.slug, confirm: 'Delete site', danger: true,
    });
    if (!ok) return;
    await api('DELETE', base);
    ctx.afterDelete();
  }, 'danger');
  el.id = 'a-delete-site';
  return el;
};

export function danger(ctx) {
  const { site, operator } = ctx;
  const shown = h('div');
  return h('div', { class: 'view' },
    operator && [
      h('p', { class: 'eyebrow rule', text: 'Operator limits' }),
      form([
        setting('status', { options: ['active', 'suspended'], value: site.status }),
        setting('quota_chars_per_day', { type: 'number', value: site.quota_chars_per_day, min: 0 }),
        setting('max_new_posts_per_day', { type: 'number', value: site.max_new_posts_per_day, min: 0 }),
      ], { save: true, onSubmit: (v) => ctx.save(v) }),
    ],
    h('p', { class: 'eyebrow rule', text: 'Keys' }),
    h('p', { class: 'lede', text: 'Makes a new site key and a new site secret. The badge tag on your pages and your publish hook stop working until you update them.' }),
    rotateKeys(ctx, shown),
    shown,
    h('p', { class: 'eyebrow rule', text: 'Delete this site' }),
    h('p', { class: 'lede', text: 'Deletes the site, its audio, its articles and its podcast feed.' }),
    deleteSite(ctx));
}
