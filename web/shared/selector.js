// Pure helpers that turn a picked element chain (see picker.js) into candidate
// CSS selectors. No DOM: the frame supplies {tag, id, classes, nth, of, words, attrs}.

const UTILITY = /^(m|p)[trblxy]?-|^(w|h|min-w|min-h|max-w|max-h|text|bg|flex|grid|gap|space-[xy]|items|justify|content|place|border|rounded|shadow|font|leading|tracking|z|top|left|right|bottom|inset|col|row|order|overflow|opacity|transition|duration|ease|cursor|select|align|whitespace|break|list|object|fill|stroke|sr)-/;
const BARE = /^(container|wrapper|row|col|clearfix|active|hidden|flex|grid|block|inline|relative|absolute|fixed|sticky)$/;
const TAGS = ['article', 'main', 'section', 'blockquote', 'figure', 'pre', 'li'];
const HEX = /^(?=.*[0-9])[0-9a-f]{5,}$/i; // a hash token always carries a digit: keeps "feed", drops "2f8a1c"
const PAGE_ID = /\d{3}|(?=[0-9a-f]*[0-9])[0-9a-f]{6,}/i;

export const cssIdent = (value) => {
  const rest = String(value ?? '').replace(/[^A-Za-z0-9_-]/gu, (ch) => `\\${ch}`);
  if (!rest) return null;
  if (/^[0-9]/.test(rest)) return `\\3${rest[0]} ${rest.slice(1)}`;
  if (/^-[0-9]/.test(rest)) return `${rest[0]}\\3${rest[1]} ${rest.slice(2)}`;
  return rest;
};

const usable = (name) => {
  const bare = String(name).replace(/^[a-z]+:/i, '');
  if (/[:[%]/.test(bare)) return false;
  if (name.includes('__') && /[A-Z0-9]/.test(name.slice(name.lastIndexOf('__') + 2))) return false; // css-modules name__hash
  if (bare.split(/[-_]/).some((t) => HEX.test(t))) return false;
  return !UTILITY.test(bare) && !BARE.test(bare);
};

// pp-article / pp-exclude are the picker's outline markers (see picker.js), never the page's own classes.
const classes = (item) => (Array.isArray(item?.classes) ? item.classes : []).filter((c) => c !== 'pp-article' && c !== 'pp-exclude');
const classOf = (item) => classes(item).find((c) => usable(c) && cssIdent(c)) || '';
const idOf = (item) => (item?.id && cssIdent(item.id) ? item.id : '');
const handleOf = (item) => (classOf(item) ? `.${cssIdent(classOf(item))}` : TAGS.includes(item?.tag) ? item.tag : '');
const anchorOf = (item) => (classOf(item) ? `.${cssIdent(classOf(item))}` : ['article', 'main'].includes(item?.tag) ? item.tag : '');

function positional(chain) {
  const steps = [];
  let head = '';
  for (let i = 0; i < chain.length && steps.length < 4; i++) {
    const item = chain[i] || {};
    if (item.tag === 'html') break;
    if (i > 0) {
      const cls = classOf(item);
      if (cls) { head = `.${cssIdent(cls)}`; break; }
      if (idOf(item)) { head = `#${cssIdent(idOf(item))}`; break; }
    }
    if (Number.isInteger(item.nth) && item.nth >= 1) steps.push(`${item.tag}:nth-child(${item.nth})`);
  }
  const path = steps.reverse(); // document order: the outermost step first
  return head ? [head, ...path].join(' > ') : path.join(' > ');
}

export function candidates(chain) {
  if (!Array.isArray(chain) || !chain.length) return [];
  const out = [];
  const push = (selector, reusable) => {
    if (!selector || out.length >= 3 || out.some((c) => c.selector === selector)) return;
    out.push({ selector, reusable: Boolean(reusable) });
  };
  const el = chain[0] || {};
  const marked = chain.find((item) => item?.attrs && typeof item.attrs.itemprop === 'string' && item.attrs.itemprop);
  if (marked) push(`[itemprop="${marked.attrs.itemprop.replace(/[\\"]/g, '\\$&')}"]`, true);
  push(handleOf(el), true);
  for (let i = 1; i < chain.length; i++) {
    const anchor = anchorOf(chain[i] || {});
    if (!anchor) continue;
    push(`${anchor} ${handleOf(el) || el.tag || ''}`, true);
    break;
  }
  if (idOf(el)) push(`#${cssIdent(el.id)}`, !PAGE_ID.test(el.id));
  push(positional(chain), false);
  return out;
}

// Whether a typed selector compiles at all, judged before any page is checked;
// the server still has the last word on it. The default compile reads the
// document, so it must stay inside the default: Node imports this module too.
export function parses(selector, compile = (s) => document.querySelectorAll(s)) {
  if (!selector || selector.length > 500) return true; // nothing to say here
  try {
    compile(selector);
    return true;
  } catch (err) {
    return false;
  }
}
