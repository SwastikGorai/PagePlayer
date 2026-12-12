
import { action, cap, card, chip, dialog, h, notify, num, sectionNav, size, table, when } from './ui.js';

export const price = (cents) => `$${(Number(cents) / 100).toFixed(2)}`;

const CF_SDK = 'https://sdk.cashfree.com/js/v3/cashfree.js';
let cfScript = null;

export function ensureCashfree() {
  if (typeof globalThis.Cashfree === 'function') return Promise.resolve();
  if (!cfScript) {
    cfScript = new Promise((resolve, reject) => {
      const script = document.createElement('script');
      script.src = CF_SDK;
      script.onload = () => resolve();
      script.onerror = () => {
        cfScript = null;
        reject(new Error('the cashfree checkout script could not be loaded'));
      };
      document.head.append(script);
    });
  }
  return cfScript;
}

export async function subscribeDialog({ plan, api, intent = '', refresh }) {
  let preview = null;
  try {
    preview = await api('GET', `/v1/me/billing/preview?plan_id=${plan.id}`);
  } catch {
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
  } catch {
    notify('The checkout page could not be loaded — try again.', 'error');
    await refresh?.();
  }
}

const firstCharge = (preview) => {
  if (!preview.next_charge_iso) return 'as soon as your card is authorized';
  if (preview.next_charge_approx) return 'about 2 days after your card is authorized';
  return `on ${when(preview.next_charge_iso)}`;
};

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

// Feature-by-plan comparison table shared by the billing page and signup.
// `subscription` maps a plan to its status cell; `cta` maps one to its action cell.
export function planTable(plans, info, { subscription = null, cta = null } = {}) {
  const rows = [];
  if (subscription) rows.push(['Subscription', ...plans.map(subscription)]);
  rows.push(
    ['Price', ...plans.map((p) => planPrice(p, info) || '—')],
    ['Sites', ...plans.map((p) => `${cap(p.max_sites)} ${p.max_sites === 1 ? 'site' : 'sites'}`)],
    ['Characters a month', ...plans.map((p) => cap(p.chars_per_month))],
    ['New articles a day', ...plans.map((p) => (p.max_new_posts_per_day > 0 ? `${num(p.max_new_posts_per_day)} per site` : 'Unlimited'))],
    ['Voices', ...plans.map((p) => (p.engines?.length ? p.engines.join(', ') : 'All engines'))],
  );
  if (plans.some((p) => p.description)) rows.push(['Description', ...plans.map((p) => p.description || '—')]);
  if (cta) rows.push(['', ...plans.map(cta)]);
  return table(['Feature', ...plans.map((p) => p.name)], rows, 'No plans available.');
}

const facts = (plan) => [
  `${cap(plan.max_sites)} ${plan.max_sites === 1 ? 'site' : 'sites'}`,
  `${cap(plan.chars_per_month)} characters a month`,
  plan.max_new_posts_per_day > 0 ? `${num(plan.max_new_posts_per_day)} new articles a day per site` : '',
  plan.engines.length ? `Voices: ${plan.engines.join(', ')}` : 'Every voice engine',
].filter(Boolean);

const STATUS_LABELS = {
  none: 'No subscription',
  trial: 'Free trial',
  trial_ended: 'Trial ended',
  pending_auth: 'Waiting for approval',
  active: 'Active',
  paused: 'Paused',
  past_due: 'Payment failed',
  canceled: 'Cancelled',
  card_expired: 'Card expired',
  ended: 'Ended',
  granted: 'Operator-provided',
  revoked: 'Ended by operator',
};

export function billingView(ctx) {
  const { billing, me, api, refresh } = ctx;
  const plans = ctx.plans || [];
  const info = ctx.billingOn || { on: false, trial_days: 0 };

  const canCheckout = () => !billing.pending_checkout || billing.stale_auth;
  const subscribe = () => subscribeDialog({ plan: billing.plan, api, refresh });
  const cents = resolveCents();
  const heroFacts = statusFacts();

  const statusSection = h('section', { id: 'billing-status' },
    h('p', { class: 'eyebrow rule', text: 'Subscription' }),
    h('div', { class: 'billing-hero' },
      h('div', { class: 'billing-hero-head' },
        h('h3', { text: billing.plan.name }),
        chip(STATUS_LABELS[billing.status] || billing.status,
          ['active', 'trial'].includes(billing.status) ? 'ok'
            : ['past_due', 'card_expired'].includes(billing.status) ? 'warn' : '')),
      h('p', { class: 'billing-explain', text: explanation() }),
      heroFacts.length > 0 && h('dl', { class: 'fact-grid' },
        heroFacts.map(([k, v]) => h('div', null, h('dt', { text: k }), h('dd', { text: v })))),
      checkoutAnnotation(),
      heroCta()));

  const usage = usageSection();
  const plansSec = plansSection();
  const helpItems = nextSteps();
  const help = helpItems.length > 0 && h('section', { id: 'billing-help' },
    h('p', { class: 'eyebrow rule', text: 'What happens next' }),
    h('ul', { class: 'billing-help' }, helpItems.map((t) => h('li', { text: t }))));

  return h('div', { class: 'account-layout' },
    sectionNav([
      ['billing-status', 'Subscription'],
      usage && ['billing-usage', 'Plan & usage'],
      ['billing-plans', 'Compare plans'],
      help && ['billing-help', 'What happens next'],
    ].filter(Boolean)),
    h('div', { class: 'account-main' }, statusSection, usage, plansSec, help));

  // The mandate snapshot price wins; otherwise the plan's list price. Unknown
  // prices are omitted by callers rather than shown as $0.00 (billing-issues #11).
  function resolveCents() {
    if (billing.price_cents != null) return billing.price_cents;
    const match = plans.find((p) => p.id === billing.plan.id);
    if (match && match.price_cents != null) return match.price_cents;
    return billing.plan.price_cents ?? null;
  }

  function explanation() {
    switch (billing.status) {
      case 'none': return `Try every paid feature free for ${info.trial_days} ${info.trial_days === 1 ? 'day' : 'days'}. No card required. Cancel anytime.`;
      case 'trial': return 'You have full paid access until your trial ends. Add a card any time to keep your limits — the first charge lands on your trial end date.';
      case 'pending_auth': return 'Waiting for your bank’s approval — your paid features unlock the moment it’s active.';
      case 'active': return 'Your subscription is active and your paid features are on.';
      case 'paused': return `Your subscription is paused — no new charges. You keep access until ${when(billing.current_period_end)}.`;
      case 'past_due': return 'We couldn’t process your last payment. Your limits keep working for a short while — add a card to keep your paid features.';
      case 'card_expired': return 'Your card expired. Add a new card to keep your paid limits.';
      case 'canceled': return `Your subscription is cancelled. You keep access until ${when(billing.current_period_end)}.`;
      case 'trial_ended': return 'Your free trial ended. Nothing was deleted — subscribe any time to lift the limits again.';
      case 'ended': return 'Your subscription ended. Nothing was deleted — subscribe any time to lift the limits again.';
      case 'granted': return `You’re on ${billing.plan.name} — provided by the operator.`;
      case 'revoked': return 'Billing for this account was ended by the operator.';
      default: return '';
    }
  }

  function nextSteps() {
    const access = billing.current_period_end ? `You keep access until ${when(billing.current_period_end)}.` : null;
    switch (billing.status) {
      case 'none': return [
        `Start a ${info.trial_days}-day free trial on a paid plan — no card required.`,
        'Your sites, audio and podcast feeds stay exactly as they are.',
        'Nothing is charged during the trial.',
      ];
      case 'trial': return [
        'Add a card any time before the trial ends to keep your paid limits.',
        'The first charge lands on your trial end date.',
        'If the trial ends without a card, your sites, audio and feeds are all still here — only the limits drop.',
      ];
      case 'pending_auth': return [
        'Your paid features unlock the moment your bank approves the mandate.',
        'You can cancel this attempt if it is taking too long.',
      ];
      case 'active': return [
        'Your next charge is taken automatically — keep your payment method up to date.',
        access,
      ].filter(Boolean);
      case 'paused': return ['No new charges while your subscription is paused.', access].filter(Boolean);
      case 'past_due': return [
        'Your paid limits keep working for a short while.',
        'Add a valid card as soon as you can to avoid your plan lapsing.',
        'Your sites, audio and feeds are not deleted if it lapses.',
      ];
      case 'card_expired': return [
        'Add a new card to keep your paid limits.',
        'Your sites, audio and feeds are not deleted if the plan lapses.',
      ];
      case 'canceled': return [
        access,
        'After that, your plan limits drop.',
        'Your sites, audio and feeds are not deleted.',
      ].filter(Boolean);
      case 'trial_ended':
      case 'ended': return [
        'Your sites, audio and feeds are all still here — nothing was deleted.',
        'Subscribe any time to lift the limits again.',
      ];
      case 'granted': return [
        `Your ${billing.plan.name} plan is provided by the operator.`,
        'Contact the person who runs this service about billing changes.',
      ];
      case 'revoked': return [
        'Billing for this account was ended by the operator.',
        'Contact the person who runs this service if you think this is a mistake.',
      ];
      default: return [];
    }
  }

  function nextChargeText() {
    const nc = billing.next_charge;
    if (!nc) return null;
    const amount = nc.cents != null ? `${price(nc.cents)} ` : '';
    if (!nc.iso) return `${amount}as soon as your card is authorized`.trim();
    return `${amount}${nc.approx ? 'about ' : 'on '}${when(nc.iso)}`;
  }

  function statusFacts() {
    const rows = [];
    if (cents != null && !['none', 'granted', 'revoked'].includes(billing.status)) rows.push(['Price', `${price(cents)}/month`]);
    if (billing.trial_ends_at) rows.push(['Trial ends', when(billing.trial_ends_at)]);
    if (billing.current_period_end) rows.push(['Current period ends', when(billing.current_period_end)]);
    const nc = nextChargeText();
    if (nc) rows.push(['Next charge', nc]);
    return rows;
  }

  function heroCta() {
    let btn = null;
    if (billing.status === 'trial' && canCheckout()) {
      btn = action(cents != null ? `Subscribe now — ${price(cents)}/month` : 'Subscribe now', subscribe, '');
    } else if (['trial_ended', 'ended', 'past_due', 'card_expired', 'canceled'].includes(billing.status) && canCheckout()) {
      btn = action('Subscribe', subscribe, '');
    } else if (billing.status === 'pending_auth' && billing.stale_auth) {
      btn = action('Try again', subscribe, '');
    }
    if (!btn) return null;
    return h('div', { class: 'card-cta' }, btn,
      billing.status === 'trial' && h('p', { class: 'small muted', text: 'No card is needed during the trial. The first charge lands on your trial end date; nothing is deleted if it ends.' }));
  }

  function usageSection() {
    const plan = me?.plan;
    if (!plan) return null;
    const used = me.chars_this_month || 0;
    const meter = plan.chars_per_month > 0 && h('meter', {
      min: 0, max: plan.chars_per_month, value: Math.min(used, plan.chars_per_month),
      high: plan.chars_per_month * 0.8, 'aria-label': 'Characters used this month',
    });
    return h('section', { id: 'billing-usage' },
      h('p', { class: 'eyebrow rule', text: 'Your plan & usage' }),
      h('div', { class: 'cards' },
        card('Plan', plan.name, plan.price_label && h('div', { class: 'small muted', text: plan.price_label })),
        card('Sites', num(me.site_count || 0), h('div', { class: 'small muted', text: `of ${cap(plan.max_sites)}` })),
        card('Characters this month', num(used), h('div', { class: 'small muted', text: `of ${cap(plan.chars_per_month)}` }), meter),
        card('Audio stored', size(me.stored_bytes || 0)),
        card('New articles a day', cap(plan.max_new_posts_per_day)),
        card('Voice engines', plan.engines?.length ? plan.engines.join(', ') : 'All')));
  }

  function plansSection() {
    const subCell = (p) => {
      if (p.id !== billing.plan.id) return '—';
      if (billing.status === 'none') return chip('Current plan', 'ok');
      return chip(STATUS_LABELS[billing.status] || billing.status, ['active', 'trial'].includes(billing.status) ? 'ok' : '');
    };
    return h('section', { id: 'billing-plans' },
      h('p', { class: 'eyebrow rule', text: 'Compare plans' }),
      planTable(plans, info, {
        subscription: subCell,
        cta: billing.status === 'none'
          ? (p) => (p.purchasable && p.price_cents != null ? trialCTA(p) : '—')
          : null,
      }));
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
