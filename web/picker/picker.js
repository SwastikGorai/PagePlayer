/* PagePlayer selector picker. Runs inside the sandboxed preview frame: opaque
   origin, no imports, plain classic script. It talks to the dashboard only
   through postMessage with plain JSON objects. The protocol:

   dashboard -> frame
     {type: 'pp-set', mode, content, exclude}   mode is 'browse' | 'article' | 'exclude';
                                                content is a selector whose matches get the
                                                pp-article class, exclude a list of selectors
                                                whose matches get the pp-exclude class
     {type: 'pp-count', id, selectors}          -> replies {type: 'pp-counts', id, counts};
                                                counts[i] is the match number of selectors[i],
                                                or -1 when the selector is invalid
     {type: 'pp-level', depth}                  show the outline box on the ancestor at that
                                                depth of the last picked element (the same
                                                walk as the chain), until the pointer moves

   frame -> dashboard
     {type: 'pp-ready', url, title, words}      once the document has loaded; words is the
                                                word count of document.body's text
     {type: 'pp-pick', chain}                   click while in article or exclude mode; chain
                                                runs from the nearest block-level
                                                ancestor-or-self to <body>, at most 12 entries
                                                of {tag, id, classes, nth, of, words, attrs};
                                                classes never lists the picker's own marker
                                                classes (pp-article, pp-exclude)
     {type: 'pp-link', url}                     click on or inside an <a href> while in
                                                browse mode; url is the resolved absolute URL
     {type: 'pp-escape'}                        Escape pressed while in a pick mode */
(function () {
  'use strict';

  var ARTICLE_CLASS = 'pp-article';
  var EXCLUDE_CLASS = 'pp-exclude';
  var MODE_ARTICLE_CLASS = 'pp-mode-article';
  var MODE_EXCLUDE_CLASS = 'pp-mode-exclude';
  var MAX_CHAIN = 12;

  var mode = 'browse';
  var hover = null;
  var wash = null;
  var lastChain = null;
  var pinned = null;
  var pointer = null;
  var queued = null;
  var queuedFrame = 0;

  function send(msg) {
    try { window.parent.postMessage(msg, '*'); } catch (err) {}
  }

  function asList(value) {
    return value && typeof value.forEach === 'function' ? value : [];
  }

  function displayOf(el) {
    try { return getComputedStyle(el).display || ''; } catch (err) { return ''; }
  }

  function isInlineish(el) {
    var display = displayOf(el);
    return display === 'contents' || display === 'ruby' || display.indexOf('inline') === 0;
  }

  function blockOf(node) {
    var el = node && node.nodeType === 1 ? node : node && node.parentElement;
    while (el && el !== document.body && el !== document.documentElement && isInlineish(el)) {
      el = el.parentElement;
    }
    return el && el !== document.documentElement ? el : document.body;
  }

  function wordCount(el) {
    var text = (el.textContent || '').trim();
    return text ? text.split(/\s+/).length : 0;
  }

  function classList(el) {
    // The outline markers are the picker's own; a candidate must never name them.
    var out = [];
    for (var i = 0; i < el.classList.length; i++) {
      if (el.classList[i] !== ARTICLE_CLASS && el.classList[i] !== EXCLUDE_CLASS) out.push(el.classList[i]);
    }
    return out;
  }

  function describe(el) {
    var parent = el.parentElement;
    var siblings = parent ? parent.children : [el];
    var nth = 1;
    for (var i = 0; i < siblings.length; i++) {
      if (siblings[i] === el) { nth = i + 1; break; }
    }
    var item = {
      tag: (el.tagName || '').toLowerCase(),
      id: el.id || '',
      classes: classList(el),
      nth: nth,
      of: siblings.length,
      words: wordCount(el),
      attrs: {}
    };
    var itemprop = el.getAttribute ? el.getAttribute('itemprop') : null;
    var role = el.getAttribute ? el.getAttribute('role') : null;
    if (itemprop !== null) item.attrs.itemprop = itemprop;
    if (role !== null) item.attrs.role = role;
    return item;
  }

  function walk(el) {
    var out = [];
    while (el && out.length < MAX_CHAIN) {
      out.push(el);
      if (el === document.body || !el.parentElement) break;
      el = el.parentElement;
    }
    return out;
  }

  function outline(selector, cls) {
    var found;
    try { found = document.querySelectorAll(selector); } catch (err) { return; }
    for (var i = 0; i < found.length; i++) {
      if (found[i] !== hover) found[i].classList.add(cls);
    }
  }

  function clearClass(cls) {
    var found;
    try { found = document.querySelectorAll('.' + cls); } catch (err) { return; }
    for (var i = 0; i < found.length; i++) found[i].classList.remove(cls);
  }

  function repaint(content, exclude) {
    clearClass(ARTICLE_CLASS);
    clearClass(EXCLUDE_CLASS);
    if (typeof content === 'string' && content) outline(content, ARTICLE_CLASS);
    asList(exclude).forEach(function (selector) {
      if (typeof selector === 'string' && selector) outline(selector, EXCLUDE_CLASS);
    });
  }

  function counts(selectors) {
    var out = [];
    asList(selectors).forEach(function (selector) {
      var n = -1;
      if (typeof selector === 'string') {
        try { n = document.querySelectorAll(selector).length; } catch (err) {}
      }
      out.push(n);
    });
    return out;
  }

  function setMode(next) {
    mode = next === 'article' || next === 'exclude' ? next : 'browse';
    var root = document.documentElement;
    root.classList.toggle(MODE_ARTICLE_CLASS, mode === 'article');
    root.classList.toggle(MODE_EXCLUDE_CLASS, mode === 'exclude');
    if (mode === 'browse') hideHover();
  }

  function paint(box) {
    hover.className = (mode === 'exclude' ? EXCLUDE_CLASS : ARTICLE_CLASS) + ' pp-on';
    // Geometry goes through custom properties: the stylesheet pins them under
    // !important, so page CSS cannot move, stretch or fade the box.
    hover.style.setProperty('--pp-x', box.left + 'px');
    hover.style.setProperty('--pp-y', box.top + 'px');
    hover.style.setProperty('--pp-w', box.width + 'px');
    hover.style.setProperty('--pp-h', box.height + 'px');
  }

  function hideHover() {
    pinned = null;
    if (queuedFrame) { cancelAnimationFrame(queuedFrame); queuedFrame = 0; }
    queued = null;
    if (hover) hover.className = '';
  }

  function drawHover() {
    queuedFrame = 0;
    if (!queued) return;
    var at = queued;
    queued = null;
    if (mode !== 'article' && mode !== 'exclude') return;
    var el = document.elementFromPoint(at.x, at.y);
    var block = el ? blockOf(el) : null;
    var box = block && block.getBoundingClientRect ? block.getBoundingClientRect() : null;
    if (!box || (!box.width && !box.height)) { hideHover(); return; }
    paint(box);
  }

  // The outline stays on the pinned element (a pp-level step) until the pointer
  // moves again; scroll also re-resolves what sits under the last pointer spot.
  function pin(el) {
    if (mode !== 'article' && mode !== 'exclude') return;
    var box = el && el.getBoundingClientRect ? el.getBoundingClientRect() : null;
    if (!box || (!box.width && !box.height)) return;
    pinned = el;
    paint(box);
  }

  function track(x, y) {
    pointer = { x: x, y: y };
    pinned = null;
    queued = { x: x, y: y };
    if (queuedFrame || !window.requestAnimationFrame) return;
    queuedFrame = window.requestAnimationFrame(drawHover);
  }

  function feedback() {
    if (!window.matchMedia || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;
    if (!hover.animate || !wash) return;
    // The stylesheet uses !important for colours, and keyframes lose against
    // !important: animate only transform here and opacity on the child wash.
    hover.animate([{ transform: 'scale(1.004)' }, { transform: 'scale(1)' }], { duration: 160, easing: 'ease-out' });
    wash.animate([{ opacity: 0.5 }, { opacity: 0 }], { duration: 160, easing: 'ease-out' });
  }

  function anchorOf(el) {
    while (el) {
      if (el.nodeType === 1 && el.tagName === 'A' && el.hasAttribute && el.hasAttribute('href')) return el;
      el = el.parentElement;
    }
    return null;
  }

  document.addEventListener('click', function (e) {
    if (mode === 'browse') {
      var a = anchorOf(e.target);
      if (a) {
        e.preventDefault();
        send({ type: 'pp-link', url: a.href });
      }
      return;
    }
    e.preventDefault();
    if (e.stopPropagation) e.stopPropagation();
    var block = blockOf(e.target);
    if (block) {
      lastChain = walk(block);
      send({ type: 'pp-pick', chain: lastChain.map(describe) });
      feedback();
    }
  }, true);

  document.addEventListener('pointermove', function (e) {
    if (typeof e.clientX === 'number') track(e.clientX, e.clientY);
  }, true);

  document.addEventListener('pointerleave', hideHover, true);

  document.addEventListener('scroll', function () {
    if (pinned) { pin(pinned); return; }
    if (pointer) track(pointer.x, pointer.y);
  }, { capture: true, passive: true });

  document.addEventListener('keydown', function (e) {
    if ((e.key === 'Escape' || e.key === 'Esc') && (mode === 'article' || mode === 'exclude')) {
      send({ type: 'pp-escape' });
    }
  });

  window.addEventListener('message', function (e) {
    var m = e && e.data;
    if (!m || typeof m !== 'object') return;
    if (m.type === 'pp-set') {
      setMode(m.mode);
      repaint(m.content, m.exclude);
    } else if (m.type === 'pp-count') {
      send({ type: 'pp-counts', id: m.id, counts: counts(m.selectors) });
    } else if (m.type === 'pp-level' && lastChain && typeof m.depth === 'number') {
      pin(lastChain[Math.max(0, Math.min(m.depth, lastChain.length - 1))]);
    }
  });

  function announce() {
    send({ type: 'pp-ready', url: location.href, title: document.title || '', words: wordCount(document.body) });
  }

  if (document.body) {
    hover = document.createElement('div');
    hover.id = 'pp-hover';
    wash = document.createElement('div');
    wash.className = 'pp-wash';
    hover.appendChild(wash);
    document.body.appendChild(hover);
  }
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', announce);
  } else {
    announce();
  }
})();
