  /* Theme — same storage key and same markup contract as the product shell. */
  const root = document.documentElement;
  const themeBtn = document.querySelector('.theme');

  function applyTheme(theme) {
    root.dataset.theme = theme;
    const label = theme === 'night' ? 'Switch to the day theme' : 'Switch to the night theme';
    themeBtn.setAttribute('aria-label', label);
    themeBtn.setAttribute('title', label);
  }

  let saved = null;
  try { saved = localStorage.getItem('pp-theme'); } catch (err) { /* private mode */ }
  const prefersDark = matchMedia('(prefers-color-scheme: dark)').matches;
  applyTheme(saved || (prefersDark ? 'night' : 'day'));

  themeBtn.addEventListener('click', () => {
    const next = root.dataset.theme === 'night' ? 'day' : 'night';
    try { localStorage.setItem('pp-theme', next); } catch (err) { /* ignore */ }
    applyTheme(next);
  });

  /* Dialog */
  const dialog = document.getElementById('demo-dialog');
  const prefersReduced = () => matchMedia('(prefers-reduced-motion: reduce)').matches;

  document.querySelector('[data-open-dialog]').addEventListener('click', () => {
    dialog.showModal();
    requestAnimationFrame(() => dialog.classList.add('open'));
  });
  dialog.addEventListener('cancel', (event) => { event.preventDefault(); closeDialog(); });
  dialog.addEventListener('click', (event) => { if (event.target === dialog) closeDialog(); });
  document.querySelectorAll('[data-close-dialog]').forEach((button) => {
    button.addEventListener('click', closeDialog);
  });
  function closeDialog() {
    dialog.classList.remove('open');
    const delay = prefersReduced() ? 0 : 160;
    setTimeout(() => dialog.close(), delay);
  }

  /* Toasts */
  const toastHost = document.querySelector('.toasts');
  function toast(message, kind) {
    const node = document.createElement('div');
    node.className = kind === 'error' ? 'toast error' : 'toast';
    node.textContent = message;
    const leave = () => node.remove();
    node.addEventListener('click', leave);
    while (toastHost.children.length >= 4) toastHost.firstElementChild.remove();
    toastHost.append(node);
    setTimeout(leave, 3600);
  }
  document.querySelector('[data-toast]').addEventListener('click', () => toast('Settings saved.', 'ok'));
  document.querySelector('[data-toast-error]').addEventListener('click', () => toast('That slug is already taken.', 'error'));

  /* Tabs */
  const tabs = Array.from(document.querySelectorAll('[role="tab"]'));
  function selectTab(tab) {
    tabs.forEach((other) => {
      const current = other === tab;
      other.setAttribute('aria-selected', String(current));
      other.tabIndex = current ? 0 : -1;
      document.getElementById(other.getAttribute('aria-controls')).hidden = !current;
    });
    tab.focus();
  }
  tabs.forEach((tab, index) => {
    tab.addEventListener('click', () => selectTab(tab));
    tab.addEventListener('keydown', (event) => {
      const step = event.key === 'ArrowRight' ? 1 : event.key === 'ArrowLeft' ? -1 : 0;
      if (!step) return;
      event.preventDefault();
      selectTab(tabs[(index + step + tabs.length) % tabs.length]);
    });
  });

  /* Segmented control — the thumb is measured, not guessed. */
  const seg = document.querySelector('.seg');
  const thumb = seg.querySelector('.seg-thumb');
  const segButtons = Array.from(seg.querySelectorAll('[role="radio"]'));

  function placeThumb(button, animate) {
    thumb.classList.toggle('moved', Boolean(animate));
    thumb.style.setProperty('--x', button.offsetLeft + 'px');
    thumb.style.setProperty('--sx', String(button.offsetWidth / 100));
    thumb.style.width = '100px';
  }
  const checked = segButtons.find((button) => button.getAttribute('aria-checked') === 'true');
  if (checked) placeThumb(checked, false);
  segButtons.forEach((button) => {
    button.addEventListener('click', () => {
      segButtons.forEach((other) => other.setAttribute('aria-checked', String(other === button)));
      placeThumb(button, true);
    });
  });
  addEventListener('resize', () => {
    const current = segButtons.find((button) => button.getAttribute('aria-checked') === 'true');
    if (current) placeThumb(current, false);
  });

  /* Password reveal — the field is a demo, the behaviour is the product's. */
  document.querySelector('.pw-toggle').addEventListener('click', (event) => {
    const input = event.currentTarget.parentElement.querySelector('input');
    const reveal = input.type === 'password';
    input.type = reveal ? 'text' : 'password';
    event.currentTarget.textContent = reveal ? 'Hide' : 'Show';
  });

  /* The demo form has no server; submitting must not reload the page. */
  document.querySelector('.form').addEventListener('submit', (event) => event.preventDefault());
