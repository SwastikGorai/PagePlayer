import { action, chip, disclosure, fieldError, form, h, helpTrigger, lines, minutes, num, segmented, sentence } from './ui.js';
import { setting } from './settings.js';
import { reduced } from './motion.js';
import { candidates, parses } from './selector.js';

const MODE_HINT = {
  browse: 'Click links to move around your site.',
  article: "Click the article's text. Esc to stop picking.",
  exclude: 'Click what should not be read, such as related posts. Esc to stop picking.',
};
const OUT = 'cubic-bezier(.23, 1, .32, 1)';
const matches = (n) => (n === 1 ? '1 match' : `${num(n)} matches`);

const recentsKey = (id) => `pp-content-recents-${id}`;
const readRecents = (id) => {
  try {
    const list = JSON.parse(sessionStorage.getItem(recentsKey(id)));
    return Array.isArray(list) ? list.filter((u) => typeof u === 'string') : [];
  } catch (err) { return []; }
};
const remember = (id, url) => {
  try { sessionStorage.setItem(recentsKey(id), JSON.stringify([url, ...readRecents(id).filter((u) => u !== url)].slice(0, 4))); } catch (err) {}
};
const hostOf = (url) => { try { return new URL(url).hostname.toLowerCase(); } catch (err) { return ''; } };

export function content(ctx) {
  const { api, base, site, operator } = ctx;
  const pickerOn = !operator && site.domains.length > 0;
  let mode = 'browse';
  let checked = '';
  let last = null;
  let bodyWords = -1;
  let chain = null;
  let depth = 0;
  let checkSeq = 0;
  let countSeq = 0;
  let frame = null;
  let syncTimer = 0;
  let typedCount = -1;
  let typedInvalid = false;
  let typedFor = ''; // the selector a frame or server verdict was given for; it counts only while the field holds it
  let frameCountKnown = false;
  let checking = false;
  let queuedRefresh = false;
  let candList = [];
  const pendingCounts = new Map();
  const candSpans = new Map();
  const candBtns = new Map();

  // Verdict card. One aria-live line announces (kept out of sight: the card
  // itself shows the verdict); the body is replaced per reply. The excerpts of
  // what gets read stay in the panel inside the workbench.
  const resultStatus = h('p', { class: 'sr', 'aria-live': 'polite' });
  const verdictBody = h('div', { class: 'preview-body' });
  const panelBody = h('div', { class: 'preview-body' });
  const panel = h('aside', { class: 'preview-result', 'aria-label': 'What gets read' },
    h('p', { class: 'preview-status', text: 'What gets read' }), panelBody);
  const swapBody = (next) => {
    verdictBody.replaceChildren(next);
    if (!reduced()) verdictBody.animate({ opacity: [0, 1] }, { duration: 160, easing: 'ease-out' });
  };
  const glyphOf = (cls, ...paths) => {
    const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    svg.setAttribute('class', cls);
    svg.setAttribute('viewBox', '0 0 16 16');
    svg.setAttribute('aria-hidden', 'true');
    for (const d of paths) {
      const path = document.createElementNS('http://www.w3.org/2000/svg', 'path');
      path.setAttribute('d', d);
      path.setAttribute('fill', 'none');
      path.setAttribute('stroke', 'currentColor');
      path.setAttribute('stroke-width', '2');
      path.setAttribute('stroke-linecap', 'round');
      path.setAttribute('stroke-linejoin', 'round');
      svg.append(path);
    }
    return svg;
  };
  const checkGlyph = () => glyphOf('verdict-glyph', 'M3.5 8.5 7 12l6-8');
  const warnGlyph = () => glyphOf('verdict-glyph warn', 'M8 3.5v6', 'M8 12.5h.01');
  const drawIdle = () => {
    verdict.removeAttribute('aria-busy');
    panel.removeAttribute('aria-busy');
    resultStatus.textContent = '';
    swapBody(h('p', { class: 'muted', text: 'Enter the address of an article and press Check page.' }));
    panelBody.replaceChildren();
    if (showBox) showBox.hidden = true;
  };
  const drawLoading = () => {
    verdict.setAttribute('aria-busy', 'true');
    panel.setAttribute('aria-busy', 'true');
    resultStatus.textContent = 'Reading the page…';
    swapBody(h('div', { class: 'skeleton', 'aria-hidden': 'true' },
      h('div', { class: 'bone' }), h('div', { class: 'bone w-two' }), h('div', { class: 'bone w-three' })));
    panelBody.replaceChildren(); // the old page's excerpts are gone while the new one loads
  };
  const drawResult = () => {
    verdict.removeAttribute('aria-busy');
    panel.removeAttribute('aria-busy');
    const res = last;
    if (!res) return drawIdle();
    const jsOnly = Boolean(res.problem) && res.words < res.min_words && bodyWords >= 0 && bodyWords < 30;
    resultStatus.textContent = res.problem ? 'This page would not be read.' : `Checked ${num(res.words)} words.`;
    const body = [];
    if (res.problem) body.push(h('div', { class: 'verdict-head' }, warnGlyph(), h('div', null,
      h('h3', { text: 'This page would not be read' }),
      h('p', { class: 'small muted', text: res.title || hostOf(checked) || 'Page' }))));
    else body.push(h('div', { class: 'verdict-head' }, checkGlyph(), h('div', null,
      h('h3', { text: 'Reads well' }),
      h('p', { class: 'small muted', text: res.title || hostOf(checked) || 'Page' }))));
    body.push(h('p', { class: 'preview-metric', text: `${num(res.paragraphs)} paragraph${res.paragraphs === 1 ? '' : 's'} · ${num(res.words)} word${res.words === 1 ? '' : 's'} · about ${minutes(res.words, site.speed)} min · ${num(res.chars)} character${res.chars === 1 ? '' : 's'}` }));
    body.push(h('p', { class: 'small' }, res.mode === 'auto' ? 'Automatic detection' : h('code', { text: articleValue() })));
    // Without a workbench (operator console) the card is the only place the
    // excerpts fit, as the result panel did before the workbench existed.
    if (!pickerOn) body.push(...(res.first || []).map((p) => h('p', { class: 'preview-excerpt', text: p })));
    panelBody.replaceChildren(...(res.first || []).map((p) => h('p', { class: 'preview-excerpt', text: p })));
    if (!panelBody.childNodes.length) panelBody.append(h('p', { class: 'small muted', text: 'Nothing gets read here yet.' }));
    if (!reduced() && panelBody.isConnected) panelBody.animate({ opacity: [0, 1] }, { duration: 160, easing: 'ease-out' });
    if (res.problem) {
      body.push(h('p', { role: 'alert', text: sentence(res.problem) }));
      if (jsOnly) body.push(h('p', { class: 'small', text: 'This page has almost no text in its HTML. PagePlayer reads the HTML without running JavaScript, so a page that builds its text with scripts stays empty for your visitors too.' }));
      else if (res.mode === 'auto') body.push(h('p', { class: 'small', text: 'Automatic detection did not find a full article here. Pick the article on the page, or type a selector.' }));
      else if (!res.matches) body.push(h('p', { class: 'small', text: 'This selector matches nothing on this page.' }));
      else body.push(h('p', { class: 'small', text: `The selector matches ${num(res.matches)} elements, but they hold only ${num(res.words)} words.` }));
    }
    if (pickerOn) {
      // A saved selector that matches nothing has its own wording: Pick again.
      const again = res.problem && !jsOnly && res.mode !== 'auto' && !res.matches;
      body.push(res.problem
        ? h('div', { class: 'row' },
            h('button', { class: 'btn slim', type: 'button', text: again ? 'Pick again' : 'Pick the article', onclick: () => startPick('article') }),
            h('button', { class: 'btn quiet slim', type: 'button', text: 'Leave something out', onclick: () => startPick('exclude') }))
        : h('div', { class: 'verdict-ask' },
            h('p', { class: 'small', text: 'Not quite right?' }),
            h('div', { class: 'row' },
              h('button', { class: 'btn quiet slim', type: 'button', text: 'Pick the article', onclick: () => startPick('article') }),
              h('button', { class: 'btn quiet slim', type: 'button', text: 'Leave something out', onclick: () => startPick('exclude') }))));
    }
    swapBody(h('div', null, body));
    if (showBox) showBox.hidden = false;
  };
  const drawError = (err) => {
    verdict.removeAttribute('aria-busy');
    panel.removeAttribute('aria-busy');
    resultStatus.textContent = 'The page could not be checked.';
    if (/invalid CSS selector/i.test(err.message) && articleValue()) {
      typedInvalid = true;
      typedFor = articleValue();
      frameCountKnown = true;
      typedCount = -1;
      drawCounts();
    }
    swapBody(h('p', { role: 'alert', text: sentence(err.message) }));
  };

  // Frame plumbing. The frame has an opaque origin: accept a message only when
  // event.source is our frame, and shape-check everything read from it.
  const post = (msg) => { try { frame?.contentWindow?.postMessage(msg, '*'); } catch (err) {} };
  const articleValue = () => (articleInput ? articleInput.value.trim() : site.content_selector || '');
  const excludeValue = () => (excludeInput ? lines(excludeInput.value) : site.exclude_selectors || []);
  const sendSet = () => post({ type: 'pp-set', mode, content: articleValue(), exclude: excludeValue() });
  const candSelectors = () => (chain ? candidates(chain.slice(depth)).map((c) => c.selector) : []);
  const askCounts = (selectors, kind) => {
    if (!frame || !selectors.length) return;
    const id = ++countSeq;
    pendingCounts.set(id, { kind, selectors });
    post({ type: 'pp-count', id, selectors });
  };
  const loadFrame = (url) => {
    if (!pickerOn) return;
    const src = `${base}/preview/document?url=${encodeURIComponent(url)}`;
    if (!frame) {
      frame = h('iframe', { sandbox: 'allow-scripts', referrerPolicy: 'no-referrer', title: `Preview of ${hostOf(url)}` });
      frameBox.replaceChildren(frame);
    }
    frame.title = `Preview of ${hostOf(url)}`;
    frame.src = src;
    framePage.setAttribute('aria-label', `Preview of ${hostOf(url)}`);
  };

  const check = async (raw) => {
    const url = String(raw || '').trim();
    const host = hostOf(url);
    if (!url) throw fieldError(new Error('Enter the address of an article.'), 'url');
    if (!site.domains.includes(host)) throw fieldError(new Error(`${host} is not a verified domain of this site`), 'url');
    const mySeq = ++checkSeq;
    checking = true;
    drawLoading();
    try {
      const res = await api('POST', `${base}/preview`, { url, content_selector: articleValue(), exclude_selectors: excludeValue(), candidates: candSelectors() });
      if (mySeq !== checkSeq) return;
      checked = url;
      last = res;
      bodyWords = -1;
      chain = null; // a new page invalidates the old pick
      depth = 0;
      inspector.hidden = true;
      remember(site.id, url);
      drawRecents();
      drawResult();
      loadFrame(url);
    } catch (err) {
      if (mySeq !== checkSeq) return;
      // the address is what failed: back out of loading and blame the input
      if (last) drawResult();
      else drawIdle();
      throw fieldError(err, 'url');
    } finally {
      if (mySeq === checkSeq) {
        checking = false;
        if (queuedRefresh) {
          queuedRefresh = false;
          refresh();
        }
      }
    }
  };
  const refresh = async () => {
    if (!checked || checking) {
      if (checking) queuedRefresh = true;
      return;
    }
    const mySeq = ++checkSeq;
    try {
      const res = await api('POST', `${base}/preview`, { url: checked, content_selector: articleValue(), exclude_selectors: excludeValue(), candidates: candSelectors() });
      if (mySeq !== checkSeq) return;
      last = res;
      drawResult();
      applyCandidates(res);
      if (!frameCountKnown && articleValue()) {
        typedCount = typeof res.matches === 'number' ? res.matches : -1;
        drawCounts();
      }
    } catch (err) {
      if (mySeq !== checkSeq) return;
      drawError(err);
    }
  };
  const follow = (href) => {
    if (mode !== 'browse') return;
    let url;
    try { url = new URL(href, checked || undefined); } catch (err) { return; }
    if (!site.domains.includes(url.hostname.toLowerCase())) return;
    if (checked && `${url.origin}${url.pathname}${url.search}` === checked.split('#')[0]) return;
    if (urlInput) urlInput.value = href;
    check(href).catch(() => {});
  };

  // Inspector: the picked chain, Narrower/Wider, and the candidate offers.
  const inspector = h('div', { class: 'inspector', hidden: true });
  const swapIn = (box, next, after) => {
    const old = box.firstElementChild;
    if (!old || reduced()) {
      box.replaceChildren(next);
      if (after) after();
      if (old && !reduced()) next.animate({ opacity: [0, 1] }, { duration: 160, easing: 'ease-out' });
      return;
    }
    old.animate({ opacity: [1, 0] }, { duration: 90, easing: 'ease-out', fill: 'forwards' }).finished.catch(() => {}).then(() => {
      if (!box.isConnected) return;
      box.replaceChildren(next);
      if (after) after();
      next.animate({ opacity: [0, 1] }, { duration: 160, easing: 'ease-out' });
    });
  };
  const nameOf = (item) => `${item.tag || '?'}${item.id ? `#${item.id}` : ''}${(Array.isArray(item.classes) ? item.classes : []).filter((c) => typeof c === 'string').map((c) => `.${c}`).join('')}`;
  const inspectorBody = () => {
    const at = chain[Math.min(depth, chain.length - 1)] || {};
    candSpans.clear();
    candBtns.clear();
    const list = h('div', { class: 'cand-list' }, candList.map((c) => {
      const count = h('span', { class: 'cand-count', text: '…' });
      candSpans.set(c.selector, count);
      const btn = h('button', { class: 'cand', type: 'button', onclick: () => commit(c.selector) },
        h('code', { text: c.selector }), count, chip(c.reusable ? 'Works on other pages' : 'Only this page', c.reusable ? 'ok' : 'warn'));
      candBtns.set(c.selector, btn);
      return btn;
    }));
    return h('div', { class: 'inspector-in' },
      h('div', { class: 'row' },
        h('code', { text: nameOf(at) }),
        h('span', { class: 'small muted', text: `about ${num(Number.isFinite(at.words) ? at.words : 0)} words` }),
        h('button', { class: 'btn quiet slim', type: 'button', text: 'Narrower', disabled: depth === 0, onclick: () => step(-1) }),
        h('button', { class: 'btn quiet slim', type: 'button', text: 'Wider', disabled: depth >= chain.length - 1, onclick: () => step(1) })),
      candList.length ? list : h('p', { class: 'small muted', text: 'No candidate selector for this element. Use Wider, or type one in Settings.' }));
  };
  const drawInspector = (fresh) => {
    candList = candidates(chain.slice(depth));
    const next = inspectorBody();
    // Rebuilding the inspector unmounts the focused step button, which would
    // drop focus to the body; remember it and hand focus back once rebuilt.
    const held = inspector.contains(document.activeElement)
      && (document.activeElement.textContent === 'Narrower' || document.activeElement.textContent === 'Wider') ? document.activeElement.textContent : '';
    const refocus = () => {
      if (!held) return;
      const steps = [...next.querySelectorAll('button')].filter((b) => b.textContent === 'Narrower' || b.textContent === 'Wider');
      const target = steps.find((b) => b.textContent === held && !b.disabled) || steps.find((b) => !b.disabled);
      if (target) target.focus({ preventScroll: true });
    };
    if (inspector.hidden) {
      inspector.hidden = false;
      inspector.replaceChildren(next);
      if (!reduced()) {
        inspector.animate([{ height: '0px', overflow: 'hidden' }, { height: `${inspector.offsetHeight}px`, overflow: 'hidden' }], { duration: 220, easing: OUT });
        next.animate({ opacity: [0, 1] }, { duration: 160, easing: 'ease-out' });
      }
    } else swapIn(inspector, next, refocus);
    if (fresh && !reduced()) inspector.querySelector('.cand-list')?.animate({ opacity: [0, 1] }, { duration: 160, easing: 'ease-out' });
  };
  const step = (d) => {
    depth = Math.max(0, Math.min(chain.length - 1, depth + d));
    post({ type: 'pp-level', depth });
    drawInspector(false);
    askCounts(candSelectors(), 'cand');
    refresh();
  };
  const applyCandidates = (res) => {
    const held = document.activeElement; // the reply may hide the candidate that holds focus
    for (const c of Array.isArray(res.candidates) ? res.candidates : []) {
      if (!c || typeof c.selector !== 'string') continue;
      const btn = candBtns.get(c.selector);
      if (!btn) continue;
      if (c.valid === false || c.matches === 0) btn.hidden = true;
      else if (typeof c.matches === 'number' && candSpans.get(c.selector)) candSpans.get(c.selector).textContent = matches(c.matches);
    }
    if (held && held.hidden && [...candBtns.values()].includes(held)) {
      const steps = [...inspector.querySelectorAll('button')].filter((b) => b.textContent === 'Narrower' || b.textContent === 'Wider');
      const target = [...candBtns.values()].find((b) => !b.hidden) || steps.find((b) => !b.disabled);
      if (target) target.focus({ preventScroll: true });
    }
  };

  // Settings rows. The inputs are the single source of truth: picking writes
  // into them and dispatches input, so dirty tracking and discard keep working.
  const summaryEl = h('p', { class: 'small' });
  const countLine = h('p', { class: 'small muted', hidden: true });
  let articleInput = null;
  let articleMsg = null;
  let excludeInput = null;
  let chipsBox = null;
  let urlInput = null;
  const setArticleMsg = (text) => {
    articleMsg.textContent = text;
    if (text) {
      articleInput.setAttribute('aria-invalid', 'true');
      articleInput.setAttribute('aria-describedby', articleMsg.id);
    } else {
      articleInput.removeAttribute('aria-invalid');
      articleInput.removeAttribute('aria-describedby');
    }
  };
  // One predicate for both writers of the field's message (drawCounts and
  // showProblem), so the error cannot blink off while the selector is still
  // bad. A stale verdict counts only while the field holds the selector it was
  // given for; parses() catches bad selectors before any page has been checked.
  const badSelector = (v) => Boolean((typedInvalid && v === typedFor) || !parses(v));
  const validateSel = (v) => (badSelector(v) ? 'Not a valid CSS selector.' : '');
  const validateList = (list) => {
    const bad = (Array.isArray(list) ? list : []).find((sel) => !parses(sel));
    return bad ? `Not a valid CSS selector: ${bad}` : '';
  };
  const drawSummary = () => {
    const sel = articleValue();
    // Custom with nothing in the field yet must say how to get a selector.
    if (!sel && articleSeg.value === 'custom') summaryEl.textContent = 'Pick the article on a checked page, or type a selector in Advanced setup.';
    else if (!sel) summaryEl.textContent = 'PagePlayer finds the article on its own. Works for most blogs and magazines.';
    else {
      const n = frameCountKnown ? typedCount : last && typeof last.matches === 'number' ? last.matches : -1;
      summaryEl.replaceChildren(...[h('code', { text: sel }),
        checked && n >= 0 ? h('span', { class: 'muted', text: ` — matches ${num(n)} element${n === 1 ? '' : 's'} on this page` }) : null].filter(Boolean));
    }
  };
  const drawCounts = () => {
    if (!articleInput) return; // plain fields (operator, unverified): no live count
    const sel = articleValue();
    if (sel && badSelector(sel)) {
      countLine.hidden = true;
      setArticleMsg('Not a valid CSS selector.');
    } else {
      setArticleMsg('');
      const n = frameCountKnown ? typedCount : last && typeof last.matches === 'number' ? last.matches : -1;
      countLine.hidden = !sel;
      if (sel && n >= 0) countLine.textContent = n === 0 ? 'Matches no elements on this page.' : `Matches ${num(n)} element${n === 1 ? '' : 's'}.`;
      else countLine.textContent = '';
    }
    drawSummary();
  };
  const articleSeg = segmented({
    label: 'Article selector mode', options: [['auto', 'Automatic'], ['custom', 'Custom']],
    value: site.content_selector ? 'custom' : 'auto',
    onChange: (v) => {
      // Custom with an empty field only changes the summary line; the Advanced
      // disclosure opens on explicit request alone (its summary, Docs links).
      if (v === 'auto' && articleValue()) {
        articleInput.value = '';
        articleInput.dispatchEvent(new Event('input', { bubbles: true }));
      }
      drawSummary();
    },
  });
  const drawExcludeChips = () => {
    if (!chipsBox) return;
    const list = excludeInput ? lines(excludeInput.value) : [];
    chipsBox.replaceChildren(...(list.length ? list.map((sel) => h('span', { class: 'chip-btn exclude' }, h('code', { text: sel }),
      h('button', {
        class: 'chip-x', type: 'button', 'aria-label': `Remove ${sel}`,
        onclick: (event) => {
          const index = [...chipsBox.querySelectorAll('.chip-x')].indexOf(event.currentTarget);
          const held = document.activeElement === event.currentTarget;
          excludeInput.value = lines(excludeInput.value).filter((s) => s !== sel).join('\n');
          // Dispatching input redraws the chips (and marks the form dirty); refocus
          // only after that, or the redraw would unmount the button again.
          excludeInput.dispatchEvent(new Event('input', { bubbles: true }));
          if (held) {
            const rest = [...chipsBox.querySelectorAll('.chip-x')];
            const target = rest[Math.min(index, rest.length - 1)] || chipsBox.parentElement.querySelector('button');
            if (target) target.focus({ preventScroll: true });
          }
        },
      }))) : [h('span', { class: 'small muted', text: 'Nothing is left out.' })]));
  };
  const renderArticle = (input, message) => {
    articleInput = input;
    articleMsg = message;
    input.addEventListener('input', queueSync);
    return h('div', { class: 'setting-row' },
      h('div', { class: 'eyebrow' }, 'Article', helpTrigger('content_selector', 'Article')),
      h('div', { class: 'setting-control' }, articleSeg.el, summaryEl));
  };
  const renderExclude = (input, message) => {
    excludeInput = input;
    chipsBox = h('div', { class: 'row' });
    drawExcludeChips();
    input.addEventListener('input', () => { drawExcludeChips(); queueSync(); });
    // One Advanced disclosure holds both typed fields, so the Docs deep links
    // find them through the field ids and open it by opening their <details>.
    return [h('div', { class: 'setting-row' },
      h('div', { class: 'eyebrow' }, 'Leave out', helpTrigger('exclude_selectors', 'Leave out')),
      h('div', { class: 'setting-control' }, chipsBox)),
      disclosure('Advanced setup',
        h('p', { class: 'small muted', text: 'You can type the selectors here instead of picking them on the page.' }),
        h('label', { class: 'field' }, h('span', { text: 'Article selector' }), articleInput, countLine, articleMsg),
        h('label', { class: 'field' }, h('span', { text: 'Selectors to leave out' }), input, message))];
  };
  // One debounced sync per pause: repaint the outlines, ask the frame for the
  // live count, and refresh the result from the server.
  const sync = () => {
    if (!articleValue()) {
      typedInvalid = false;
      frameCountKnown = false;
      typedCount = -1;
    }
    articleSeg.set(articleValue() ? 'custom' : 'auto');
    sendSet();
    const sel = articleValue();
    if (sel) askCounts([sel], 'typed');
    drawCounts();
    refresh();
  };
  const queueSync = () => {
    clearTimeout(syncTimer);
    syncTimer = setTimeout(sync, 300);
  };
  const commit = (selector) => {
    if (mode === 'browse') return; // picking stopped between the pick and this click
    const picked = mode; // article goes back to idle by itself; exclude keeps picking
    // setMode hides the inspector and banner; if one of them held focus, hand it
    // to the summary: a stable node, unlike the card body that refresh rebuilds.
    const held = inspector.contains(document.activeElement) || banner.contains(document.activeElement) ? document.activeElement : null;
    frameCountKnown = false; // counts for the old selector are stale; sync refills
    typedCount = -1;
    countLine.hidden = true;
    countLine.textContent = '';
    if (picked === 'article') {
      articleInput.value = selector;
      articleSeg.set('custom');
    } else {
      const list = lines(excludeInput.value);
      if (!list.includes(selector)) excludeInput.value = [...list, selector].join('\n');
      drawExcludeChips();
    }
    drawSummary();
    (picked === 'article' ? articleInput : excludeInput).dispatchEvent(new Event('input', { bubbles: true }));
    if (picked === 'article') {
      setMode('browse'); // one article selector: done picking; step back to the simple view
      if (showBox && showBox.open) showBox.querySelector('summary').click();
      if (held && showBox) showBox.querySelector('summary').focus({ preventScroll: true });
    } else sendSet();
  };
  // Customers get the segmented rows and the Advanced disclosure even before a
  // domain is verified; only the operator console falls back to plain fields.
  const settingsForm = form(!operator
    ? [
        setting('content_selector', { value: site.content_selector, validate: validateSel, render: renderArticle }),
        setting('exclude_selectors', { type: 'lines', value: site.exclude_selectors, validate: validateList, render: renderExclude }),
      ]
    : [
        setting('content_selector', { value: site.content_selector, validate: validateSel }),
        setting('exclude_selectors', { type: 'lines', value: site.exclude_selectors, validate: validateList }),
      ], {
    save: true,
    discard: 'Discard',
    onDiscard: () => {
      typedInvalid = false;
      frameCountKnown = false;
      typedCount = -1;
      drawExcludeChips();
      sync();
    },
    onSubmit: async (v) => {
      try {
        await ctx.save({ content_selector: v.content_selector, exclude_selectors: v.exclude_selectors });
      } catch (err) {
        if (/content selector/i.test(err.message)) throw fieldError(err, 'content_selector');
        if (/exclude selector/i.test(err.message)) throw fieldError(err, 'exclude_selectors');
        throw err;
      }
      ctx.announce('Saved');
    },
  });
  if (!operator) drawSummary();

  // Prepare audio ahead.
  const sitemapValidate = (v) => {
    if (!v) return '';
    if (!site.domains.length) return 'A sitemap must live on a verified domain. Verify a domain first.';
    let u;
    try { u = new URL(v); } catch (err) { return 'Enter an http(s) address.'; }
    if (u.protocol !== 'https:' && u.protocol !== 'http:') return 'Enter an http(s) address.';
    return site.domains.includes(u.hostname.toLowerCase()) ? '' : `${u.hostname.toLowerCase()} is not a verified domain of this site`;
  };
  const prewarmNote = h('p', { class: 'small muted', role: 'status' });
  const prewarmBtn = action('Read the sitemap now', async () => {
    // The action reads the saved address; refuse it while edits are unsaved.
    if ('dirty' in sitemapForm.dataset) {
      prewarmNote.textContent = 'Save the new sitemap address first.';
      return;
    }
    const v = String(sitemapForm.elements.sitemap_url?.value || '').trim();
    if (!v) {
      prewarmNote.textContent = 'This site has no sitemap address yet.';
      return;
    }
    const r = await api('POST', `${base}/prewarm`);
    prewarmNote.textContent = `Queued ${num(r.queued)} articles. About ${num(r.estimated_minutes)} minutes.`;
  }, 'quiet', { onError: (err) => { prewarmNote.textContent = err.status === 429 ? 'Too soon. Wait a minute, then try again.' : sentence(err.message); } });
  prewarmBtn.id = 'a-prewarm';
  const sitemapForm = form([setting('sitemap_url', { value: site.sitemap_url, validate: sitemapValidate })], {
    save: true,
    onSubmit: async (v) => {
      try { await ctx.save({ sitemap_url: v.sitemap_url }); } catch (err) { throw fieldError(err, 'sitemap_url'); }
      ctx.announce('Saved');
    },
  });
  // Same row as Save: save the address, then read it — one pair of actions.
  sitemapForm.querySelector('.form-actions')?.append(prewarmBtn);

  // Address bar and recents.
  const addrForm = form([{
    name: 'url', type: 'url', required: true, placeholder: `https://${site.domains[0] || 'example.com'}/an-article`,
    render: (input, message) => {
      urlInput = input;
      return h('label', { class: 'field' }, h('span', { text: 'Article address' }), input, message);
    },
  }], { submit: 'Check page', done: '', busy: 'Checking…', onSubmit: (v) => check(v.url) });
  addrForm.classList.add('addr-form');
  const recentsBox = h('div', { class: 'recents row', hidden: true });
  const drawRecents = () => {
    const list = readRecents(site.id);
    recentsBox.hidden = !list.length;
    recentsBox.replaceChildren(...list.map((u) => h('button', {
      class: 'btn quiet slim', type: 'button', text: u.replace(/^https?:\/\//, ''), title: u,
      onclick: () => { if (urlInput) urlInput.value = u; check(u).catch(() => {}); },
    })));
  };
  drawRecents();

  // Pick mode and workbench. Idle is browse: clicking links in the preview
  // moves around the site. Picking starts only from the verdict card, and the
  // workbench stays collapsed until "Show me on the page" is opened or a pick
  // starts; the frame already loads inside it after a successful check.
  const hint = h('p', { class: 'small muted', text: MODE_HINT.browse });
  const banner = h('div', { class: 'pick-banner', hidden: true }, hint,
    h('button', { class: 'btn quiet slim', type: 'button', text: 'Stop picking', onclick: () => stopPicking() }));
  const legend = h('p', { class: 'legend' }, h('span', { class: 'article' }, h('i'), 'Article'), h('span', { class: 'exclude' }, h('i'), 'Left out'));
  const pickHead = h('div', { class: 'pick-head' }, legend, h('p', { class: 'small muted pick-caption', text: MODE_HINT.browse }));
  const frameBox = h('div', { class: 'preview-frame' },
    h('div', { class: 'empty' }, h('p', { class: 'empty-title', text: 'Nothing checked yet' }), h('p', { text: 'Check a page to see it here and pick the article.' })));
  const framePage = h('section', { class: 'preview-page', 'aria-label': 'Page preview' }, frameBox,
    h('p', { class: 'small muted preview-caption', text: "Shown as PagePlayer fetches it: the page's HTML, without JavaScript." }));
  const previewGrid = h('div', { class: 'preview-grid' }, framePage, panel);
  const scrollPreview = () => previewGrid.scrollIntoView({ block: 'nearest', behavior: reduced() ? 'auto' : 'smooth' });
  const setMode = (next) => {
    if (next !== mode) {
      chain = null;
      depth = 0;
      inspector.hidden = true;
    }
    mode = next;
    hint.textContent = MODE_HINT[next];
    banner.hidden = next === 'browse';
    frameBox.classList.toggle('mode-article', next === 'article');
    frameBox.classList.toggle('mode-exclude', next === 'exclude');
    sendSet();
  };
  let scrollTimer = 0;
  const startPick = (next) => {
    const open = showBox.open;
    if (!open) showBox.querySelector('summary').click();
    setMode(next);
    // The disclosure opens with a height animation; wait for it, or the preview
    // scrolls to where the collapsed layout put it.
    clearTimeout(scrollTimer);
    scrollTimer = setTimeout(scrollPreview, open || reduced() ? 0 : 240);
  };
  // Stop picking hides the banner under the focused button; hand focus to the
  // summary. Esc and the frame's pp-escape leave focus in the frame untouched.
  const stopPicking = () => {
    const held = banner.contains(document.activeElement);
    setMode('browse');
    if (held) showBox.querySelector('summary').focus({ preventScroll: true });
  };
  // The workbench disclosure sits outside the card: the card keeps its 760px
  // cap for the verdict text, the preview grid gets the full container width.
  const showBox = pickerOn ? disclosure('Show me on the page', banner, inspector, pickHead, previewGrid) : null;
  if (showBox) showBox.classList.add('show-page');
  const verdict = h('aside', { class: 'verdict' }, resultStatus, verdictBody);

  const onMessage = (event) => {
    if (!frame || event.source !== frame.contentWindow) return;
    const m = event.data;
    if (!m || typeof m !== 'object' || typeof m.type !== 'string') return;
    if (m.type === 'pp-ready') {
      bodyWords = typeof m.words === 'number' && m.words >= 0 ? Math.floor(m.words) : -1;
      pendingCounts.clear(); // the old document is gone; its counts never arrive
      sendSet();
      if (last) drawResult();
    } else if (m.type === 'pp-pick') {
      if (!Array.isArray(m.chain) || !m.chain.length || !m.chain.every((it) => it && typeof it === 'object' && typeof it.tag === 'string')) return;
      chain = m.chain;
      depth = 0;
      drawInspector(true);
      post({ type: 'pp-level', depth: 0 });
      askCounts(candSelectors(), 'cand');
      refresh();
    } else if (m.type === 'pp-counts' && Number.isInteger(m.id) && Array.isArray(m.counts)) {
      const q = pendingCounts.get(m.id);
      pendingCounts.delete(m.id);
      if (!q) return;
      if (q.kind === 'typed') {
        typedCount = typeof m.counts[0] === 'number' ? m.counts[0] : -1;
        typedInvalid = typedCount < 0;
        typedFor = q.selectors[0]; // the verdict is about the selector that was asked
        frameCountKnown = true;
        drawCounts();
      } else q.selectors.forEach((sel, i) => {
        const n = m.counts[i];
        if (candSpans.get(sel) && typeof n === 'number') candSpans.get(sel).textContent = n < 0 ? '—' : n === 0 ? 'No match' : matches(n);
      });
    } else if (m.type === 'pp-link' && typeof m.url === 'string') {
      follow(m.url);
    } else if (m.type === 'pp-escape') {
      setMode('browse');
    }
  };
  const onKey = (event) => { if (event.key === 'Escape' && mode !== 'browse') setMode('browse'); };
  addEventListener('message', onMessage);
  document.addEventListener('keydown', onKey);
  ctx.onLeave(() => {
    removeEventListener('message', onMessage);
    document.removeEventListener('keydown', onKey);
    clearTimeout(syncTimer);
    clearTimeout(scrollTimer);
  });

  drawIdle();
  return h('div', { class: 'view content' },
    !operator && !site.domains.length && h('div', { class: 'callout warn' },
      h('p', { class: 'callout-title', text: 'Verify a domain first' }),
      h('p', { text: 'Checking a page, picking the article and preparing audio ahead all need a verified domain: audio is made only for pages on domains this site has verified.' }),
      h('a', { class: 'callout-link', href: ctx.link('install'), text: 'Go to Install' })),
    // Boolean(): a bare `||` chain of numbers evaluates to 0, which h() would append as text
    Boolean(operator || site.domains.length) && [
      h('p', { class: 'eyebrow rule', text: 'Check an article' }),
      addrForm,
      recentsBox,
      verdict,
      showBox,
    ],
    h('p', { class: 'eyebrow rule', text: 'Settings' }),
    settingsForm,
    h('p', { class: 'small muted', text: `These apply to every article of ${site.name}. Check another article to confirm they fit there too.` }),
    h('p', { class: 'eyebrow rule', text: 'Prepare audio ahead' }),
    h('p', { class: 'small muted', text: 'Reads the sitemap now and queues every new or changed article at low priority.' }),
    sitemapForm,
    prewarmNote);
}
