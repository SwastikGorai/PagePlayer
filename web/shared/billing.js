// Billing UI: plan pricing, the overview banner and the #/billing page.
// All state comes derived from the server; the frontend never re-derives it.

import { action, cap, chip, h, notify, num, when } from './ui.js';

export const price = (cents) => `$${(Number(cents) / 100).toFixed(2)}`;

export function planPrice(plan, billing) {
  if (!billing?.on) return null;
  if (plan.price_cents == null) return h('p', { class: 'plan-price', text: 'Free' });
  if (!plan.purchasable) return null;
  return h('p', { class: 'plan-price' },
    `${price(plan.price_cents)} / month `,
    billing.trial_days ? h('span', { class: 'plan-trial', text: `· ${billing.trial_days}-day free trial` }) : null);
}

const billingLink = (text) => h('a', { class: 'callout-link', href: '#/billing', text });

export function billingBanner(billing) {
  if (!billing?.on) return null;
  switch (billing.status) {
    case 'trial':
      return h('p', { class: 'billing-banner' },
        `Your free trial ends ${when(billing.trial_ends_at)}. Add a card any time to keep your limits — the first charge lands on your trial end date. `,
        billingLink('Set up billing'));
    case 'past_due':
      return h('p', { class: 'billing-banner warn' },
        'We couldn’t process your last payment. Your limits keep working for a short while. ',
        billingLink('Fix the payment'));
    case 'card_expired':
      return h('p', { class: 'billing-banner warn' },
        'Your card expired. Add a new card to keep your limits. ',
        billingLink('Add a card'));
    case 'paused':
      return h('p', { class: 'billing-banner' },
        `Your subscription is paused — no new charges. You keep access until ${when(billing.current_period_end)}.`);
    case 'trial_ended':
    case 'ended':
      return h('p', { class: 'billing-banner' },
        billing.status === 'trial_ended' ? 'Your free trial ended. ' : 'Your subscription ended. ',
        'Nothing was deleted — subscribe any time to lift the limits again. ',
        billingLink('See the plans'));
    default:
      return null;
  }
}

const planFacts = (plan) => h('ul', null,
  h('li', { text: `${cap(plan.max_sites)} ${plan.max_sites === 1 ? 'site' : 'sites'}` }),
  h('li', { text: `${cap(plan.chars_per_month)} characters a month` }),
  plan.max_new_posts_per_day > 0 && h('li', { text: `${num(plan.max_new_posts_per_day)} new articles a day per site` }),
  h('li', { text: plan.engines.length ? `Voices: ${plan.engines.join(', ')}` : 'Every voice engine' }));

const STATUS_LABELS = {
  pending_auth: 'Waiting for approval',
  active: 'Active',
  paused: 'Paused',
  past_due: 'Payment failed',
  canceled: 'Cancelled',
  card_expired: 'Card expired',
};

// The #/billing page. ctx: { billing, plans, billingOn, me, api, refresh, facts }.
export function billingView(ctx) {
  const { billing, me, api, refresh } = ctx;
  const plans = ctx.plans || [];
  const facts = ctx.facts || planFacts;
  const info = ctx.billingOn || { on: false, trial_days: 0 };

  const quiet = (text) => h('p', { class: 'lede', text });

  switch (billing.status) {
    case 'none':
      return h('div', null,
        h('p', { class: 'lede', text: 'Try every paid feature free for 7 days. No card required. Cancel anytime.' }),
        h('div', { class: 'plans' }, plans.map((p) => h('div', { class: 'card' },
          h('div', { class: 'label', text: p.price_label || 'Plan' }),
          h('h3', { text: p.name }),
          p.description && h('p', { class: 'small', text: p.description }),
          facts(p),
          planPrice(p, info),
          p.purchasable && p.price_cents != null && trialCTA(p)))));
    case 'trial':
      return h('div', { class: 'billing-hero' },
        h('h2', { text: billing.plan.name }),
        chip('Free trial', 'ok'),
        h('p', null, `Trial ends ${when(billing.trial_ends_at)} — you keep full access until then.`),
        h('p', { class: 'small muted', text: 'No card is needed during the trial. Nothing is deleted when it ends.' }));
    case 'trial_ended':
    case 'ended':
      return h('div', { class: 'billing-hero' },
        h('p', { class: 'lede', text: billing.status === 'trial_ended' ? 'Your free trial ended.' : 'Your subscription ended.' }),
        h('p', null, `Subscribe for ${price(planCents(billing, plans))}/month to lift the limits again.`),
        h('p', { class: 'small muted', text: 'Your sites, audio and feeds are all still here — nothing was deleted.' }));
    case 'granted':
      return quiet(`You’re on ${billing.plan.name} — provided by the operator.`);
    case 'revoked':
      return quiet('Billing for this account was ended by the operator.');
    default:
      return h('div', { class: 'billing-hero' },
        h('h2', { text: billing.plan.name }),
        chip(STATUS_LABELS[billing.status] || billing.status, billing.status === 'active' ? 'ok' : ''),
        h('p', null, statusLine(billing)));
  }

  function statusLine(row) {
    if (row.current_period_end) return `You keep access until ${when(row.current_period_end)}.`;
    return 'No paid period is running.';
  }

  function planCents(row, list) {
    if (row.price_cents != null) return row.price_cents;
    const match = list.find((p) => p.id === row.plan.id);
    return match && match.price_cents != null ? match.price_cents : 0;
  }

  function statusLine(row) {
    if (row.current_period_end) return `Status: ${row.status}. You keep access until ${when(row.current_period_end)}.`;
    return `Status: ${row.status}.`;
  }

  function trialCTA(plan) {
    const note = h('p', { class: 'notice', role: 'alert', hidden: true });
    const cta = action('Start 7-day free trial', async () => {
      try {
        await api('POST', '/v1/me/billing/trial', { plan_id: plan.id });
        await refresh();
      } catch (err) {
        if (err.status === 403 && /confirm your email/i.test(err.message)) {
          note.replaceChildren(`Confirm your email address before starting a trial. We sent a link to ${me.email}. `);
          note.hidden = false;
        } else {
          notify(err.message, 'error');
        }
        if (err.status === 409) await refresh();
      }
    }, '');
    return h('div', { class: 'card-cta' }, cta, note);
  }
}
