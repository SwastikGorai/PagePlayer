export const reduced = () => matchMedia('(prefers-reduced-motion: reduce)').matches;
export const mss = (s) => {
  s = Math.max(0, Math.round(s));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
};
export const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]);

const root = document.documentElement;
const toggle = document.querySelector('.theme');

function applyTheme(theme) {
  root.dataset.theme = theme;
  if (!toggle) return;
  const night = theme === 'night';
  toggle.children[0].classList.toggle('on', !night);
  toggle.children[1].classList.toggle('on', night);
  toggle.setAttribute('aria-label', night ? 'Night edition on. Switch to day edition' : 'Day edition on. Switch to night edition');
}

let saved = null;
try { saved = localStorage.getItem('pp-theme'); } catch (e) {}
applyTheme(saved || (matchMedia('(prefers-color-scheme: dark)').matches ? 'night' : 'day'));

toggle?.addEventListener('click', () => {
  const next = root.dataset.theme === 'night' ? 'day' : 'night';
  try { localStorage.setItem('pp-theme', next); } catch (e) {}
  applyTheme(next);
});

const nav = document.querySelector('.nav');
if (nav && !nav.classList.contains('ruled')) {
  const onScroll = () => nav.classList.toggle('scrolled', scrollY > 8);
  addEventListener('scroll', onScroll, { passive: true });
  onScroll();
}

const menuBtn = document.querySelector('.menu-btn');
const menu = document.getElementById('pp-menu');
if (menuBtn && menu) {
  const setOpen = (open) => {
    menu.hidden = !open;
    menuBtn.setAttribute('aria-expanded', String(open));
  };
  menuBtn.addEventListener('click', () => setOpen(menu.hidden));
  menu.addEventListener('click', (e) => e.target.closest('a') && setOpen(false));
}
