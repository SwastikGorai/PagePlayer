// Billing UI: plan pricing, the overview banner and the #/billing page.
// All state comes derived from the server; the frontend never re-derives it.

import { action, cap, chip, dialog, h, notify, num, when } from './ui.js';

export const price = (cents) => `$${(Number(cents) / 100).toFixed(2)}`;

const CF_SDK = 'https://sdk.cashfree.com/js/v3/cashfree.js';
let cfScript = null;

// Loads the Cashfree checkout SDK on first use — never before a subscribe
// click. One script serves both environments; Cashfree({mode}) picks one.
export function ensureCashfree() {
  if (typeof globalThis.Cashfree === 'function') return Promise.resolve();
  if (!cfScript) {
    cfScript = new Promise((resolve, reject) => {
      const script = document.createElement('script');
      script.src = CF_SDK;
      script.onload = () => resolve();
      script.onerror = () => {
        cfScript = null; // a failed load stays retryable
        reject(new Error('the cashfree checkout script could not be loaded'));
      };
      document.head.append(script);
    });
  }
  return cfScript;
}

// The subscribe flow: the first-charge line comes from the preview, the
// server writes only a pending checkout, and Cashfree's hosted page takes
// the card. The browser return URL is never trusted for state.
export async function subscribeDialog({ plan, api, intent = '', refresh }) {
  let preview = null;
  try {
    preview = await api('GET', `/v1/me/billing/preview?plan_id=${plan.id}`);
  } catch { // the line is optional; the subscribe still validates the plan
  }
  const name = h('input', { type: 'text', autocomplete: 'name', placeholder: 'Name on the card' });
  const phone = h('input', { type: 'tel', autocomplete: 'tel', placeholder: '+15550001111',
    required: true, pattern: '\\+?[0-9]{7,15}' });
  const ok = await dialog({
    title: intent === 'replace' ? 'Replace the card' : `Subscribe to ${plan.name}`,
    confirm: intent === 'replace' ? 'Authorize the card' : 'Subscribe',
    body: h('div', null,
      intent !== 'replace' && h('p', { class: 'small', text: facts(plan).join(' · ') }),
      intent !== 'replace' && plan.description && h('p', { class: 'small muted', text: plan.description }),
      h('p', { class: 'small muted', text: preview
        ? `First charge: ${firstCharge(preview)} — ${price(preview.price_cents)}.`
        : 'The first charge lands once your card is authorized.' }),
      h('label', { class: 'field' }, h('span', null, 'Name on the card'), name),
      h('label', { class: 'field' }, h('span', null, 'Phone'), phone),
      h('p', { class: 'small muted', text: 'Cashfree needs a phone number to set up the mandate.' })),
  });
  if (!ok) return;
  const sub = await api('POST', '/v1/me/billing/subscribe', {
    plan_id: plan.id, name: name.value.trim(), phone: phone.value.trim(),
    ...(intent ? { intent } : {}),
  });
  try {
    await ensureCashfree();
    const cf = globalThis.Cashfree({ mode: sub.cf_env });
    const result = await cf.subscriptionsCheckout({ subsSessionId: sub.subscription_session_id, redirectTarget: '_self' });
    if (result && result.error) {
      notify(result.error.message || 'The checkout could not be opened.', 'error');
      await refresh?.();
    }
  } catch { // a blocked script, a missing SDK global, a throw inside the SDK — none of these may be silent
    notify('The checkout page could not be loaded — try again.', 'error');
    await refresh?.();
  }
}

const firstCharge = (preview) => {
  if (!preview.next_charge_iso) return 'as soon as your card is authorized';
  if (preview.next_charge_approx) return 'about 2 days after your card is authorized';
  return `on ${when(preview.next_charge_iso)}`;
};

// The hosted checkout lands the browser back at ?billing=return. The URL is
// never trusted for state: it only routes here, clears itself, and asks the
// server to reconcile while the webhook lands.
export async function handleBillingReturn({ render }) {
  const params = new URLSearchParams(location.search);
  if (params.get('billing') !== 'return') return false;
  params.delete('billing');
  history.replaceState(null, '', location.pathname + (params.toString() ? `?${params.toString()}` : '') + location.hash);
  location.hash = '#/billing';
  await render({ reconcile: true });
  return true;
}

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

export const planFacts = (plan) => h('ul', null, facts(plan).map((f) => h('li', { text: f })));

// The same facts, one line — the subscribe dialog's "what you're buying" line.
const facts = (plan) => [
  `${cap(plan.max_sites)} ${plan.max_sites === 1 ? 'site' : 'sites'}`,
  `${cap(plan.chars_per_month)} characters a month`,
  plan.max_new_posts_per_day > 0 ? `${num(plan.max_new_posts_per_day)} new articles a day per site` : '',
  plan.engines.length ? `Voices: ${plan.engines.join(', ')}` : 'Every voice engine',
].filter(Boolean);

const STATUS_LABELS = {
  pending_auth: 'Waiting for approval',
  active: 'Active',
  paused: 'Paused',
  past_due: 'Payment failed',
  canceled: 'Cancelled',
  card_expired: 'Card expired',
};

// The #/billing page. ctx: { billing, plans, billingOn, me, api, refresh }.
export function billingView(ctx) {
  const { billing, me, api, refresh } = ctx;
  const plans = ctx.plans || [];
  const info = ctx.billingOn || { on: false, trial_days: 0 };

  const quiet = (text) => h('p', { class: 'lede', text });
  // A fresh pending checkout blocks a second one (double-click guard) until
  // it goes stale, about a minute in.
  const canCheckout = () => !billing.pending_checkout || billing.stale_auth;
  const subscribe = () => subscribeDialog({ plan: billing.plan, api, refresh });

  switch (billing.status) {
    case 'none':
      return h('div', null,
        h('p', { class: 'lede', text: `Try every paid feature free for ${info.trial_days} ${info.trial_days === 1 ? 'day' : 'days'}. No card required. Cancel anytime.` }),
        h('div', { class: 'plans' }, plans.map((p) => h('div', { class: 'card' },
          h('div', { class: 'label', text: p.price_label || 'Plan' }),
          h('h3', { text: p.name }),
          p.description && h('p', { class: 'small', text: p.description }),
          planFacts(p),
          planPrice(p, info),
          p.purchasable && p.price_cents != null && trialCTA(p)))));
    case 'trial':
      return h('div', { class: 'billing-hero' },
        h('h2', { text: billing.plan.name }),
        chip('Free trial', 'ok'),
        h('p', null, `Trial ends ${when(billing.trial_ends_at)} — you keep full access until then.`),
        checkoutAnnotation(),
        canCheckout() && h('div', { class: 'card-cta' },
          action(`Subscribe now — ${price(planCents(billing, plans))}/month`, subscribe, ''),
          h('p', { class: 'small muted', text: 'No card is needed during the trial. The first charge lands on your trial end date; nothing is deleted if it ends.' })));
    case 'trial_ended':
    case 'ended':
      return h('div', { class: 'billing-hero' },
        h('p', { class: 'lede', text: billing.status === 'trial_ended' ? 'Your free trial ended.' : 'Your subscription ended.' }),
        h('p', null, `Subscribe for ${price(planCents(billing, plans))}/month to lift the limits again.`),
        checkoutAnnotation(),
        canCheckout() && h('div', { class: 'card-cta' },
          action('Subscribe', subscribe, '')),
        h('p', { class: 'small muted', text: 'Your sites, audio and feeds are all still here — nothing was deleted.' }));
    case 'pending_auth':
      return h('div', { class: 'billing-hero' },
        h('h2', { text: billing.plan.name }),
        chip(STATUS_LABELS.pending_auth, ''),
        h('p', null, 'Waiting for your bank’s approval — your paid features unlock the moment it’s active.'),
        checkoutAnnotation(),
        billing.stale_auth && h('div', { class: 'card-cta' },
          action('Try again', subscribe, '')));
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

  function checkoutAnnotation() {
    if (!billing.pending_checkout) return null;
    return h('p', { class: 'small' },
      billing.stale_auth ? 'Taking a while? ' : 'Card authorization in progress… ',
      action('Cancel this attempt', async () => {
        await api('POST', '/v1/me/billing/checkout/cancel');
        await refresh();
      }));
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
    const cta = action(`Start ${info.trial_days}-day free trial`, async () => {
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
