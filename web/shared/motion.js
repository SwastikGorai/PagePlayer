// Motion primitives. Everything here follows a click, uses transform/opacity
// only, and checks prefers-reduced-motion itself: the Web Animations API is
// not affected by the CSS kill switch in tokens.css.
const OUT = 'cubic-bezier(.23, 1, .32, 1)';
const swaps = new WeakMap();

export const reduced = () => matchMedia('(prefers-reduced-motion: reduce)').matches;

export function fadeSwap(container, build) {
  for (const a of swaps.get(container) || []) a.cancel();
  const next = build();
  const old = [...container.children];
  const anims = [];
  if (!old.length) {
    container.replaceChildren(next);
    anims.push(next.animate({ opacity: [0, 1] }, { duration: 160, easing: OUT }));
  } else if (reduced()) {
    container.replaceChildren(next);
    anims.push(next.animate({ opacity: [0, 1] }, { duration: 160, easing: 'ease-out' }));
  } else {
    const gone = document.createElement('div');
    gone.className = 'swap-out';
    gone.style.setProperty('--h', `${container.offsetHeight}px`);
    gone.append(...old);
    container.append(gone);
    const out = gone.animate({ opacity: [1, 0] }, { duration: 100, easing: 'ease-out' });
    out.finished.catch(() => {}).then(() => gone.remove());
    anims.push(out);
    container.append(next);
    anims.push(next.animate({ opacity: [0, 1] }, { duration: 160, delay: 60, easing: 'ease-out', fill: 'backwards' }));
  }
  swaps.set(container, anims);
  return next;
}

export function drawCheck(svg) {
  const path = svg.querySelector('path');
  if (!path) return;
  if (reduced()) {
    svg.animate({ opacity: [0, 1] }, { duration: 160, easing: 'ease-out' });
    return;
  }
  path.style.setProperty('stroke-dasharray', '1');
  path.style.setProperty('stroke-dashoffset', '1');
  path.animate([{ strokeDashoffset: 1 }, { strokeDashoffset: 0 }], { duration: 320, easing: OUT, fill: 'forwards' });
}

export function flash(el) {
  el.classList.add('flash');
  el.animate(
    { outlineColor: ['transparent', 'var(--focus)', 'transparent', 'var(--focus)', 'transparent'] },
    { duration: 900, easing: 'ease-in-out' },
  ).finished.catch(() => {}).then(() => el.classList.remove('flash'));
}
