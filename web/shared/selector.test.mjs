import test from 'node:test';
import assert from 'node:assert/strict';
import { candidates, cssIdent, parses } from './selector.js';

const item = (tag, props = {}) => ({ tag, id: '', classes: [], nth: 1, of: 1, words: 100, attrs: {}, ...props });

test('rule 1: itemprop anywhere in the chain wins', () => {
  const chain = [item('div', { classes: ['post'] }), item('main', { attrs: { itemprop: 'articleBody' } })];
  assert.deepEqual(candidates(chain)[0], { selector: '[itemprop="articleBody"]', reusable: true });
  const quoted = candidates([item('div', { attrs: { itemprop: 'a"b' } })]);
  assert.equal(quoted[0].selector, '[itemprop="a\\"b"]');
});

test('rule 2: the element’s own usable class, else a structural tag', () => {
  assert.deepEqual(candidates([item('div', { classes: ['post-body', 'sm:p-4'] })])[0], { selector: '.post-body', reusable: true });
  assert.deepEqual(candidates([item('article')])[0], { selector: 'article', reusable: true });
  assert.deepEqual(candidates([item('span', { classes: ['clearfix'] })]), [{ selector: 'span:nth-child(1)', reusable: false }]);
});

test('hashed and utility classes are dropped', () => {
  const el = item('div', { classes: ['post__2f8a1c', 'button__2KPdT', 'sm:p-4', 'w-full', 'min-h-0', 'container', 'clearfix', 'gap-4', 'grid', 'card'] });
  assert.equal(candidates([el])[0].selector, '.card');
});

test('rule 3: the nearest qualifying ancestor qualifies the handle', () => {
  const chain = [item('p'), item('div', { classes: ['wrapper', 'entry-content'] }), item('div')];
  const got = candidates(chain);
  assert.deepEqual(got[0], { selector: '.entry-content p', reusable: true });
  assert.deepEqual(got[1], { selector: '.entry-content > p:nth-child(1)', reusable: false });
});

test('rule 4: a generated-looking id is offered this-page-only, a plain one is reusable', () => {
  assert.deepEqual(candidates([item('div', { id: 'post-123' })])[0], { selector: '#post-123', reusable: false });
  assert.deepEqual(candidates([item('div', { id: 'main-content' })])[0], { selector: '#main-content', reusable: true });
  assert.deepEqual(candidates([item('div', { id: 'feedback' })])[0], { selector: '#feedback', reusable: true });
  assert.deepEqual(candidates([item('div', { id: 'post-3f2a1b' })])[0], { selector: '#post-3f2a1b', reusable: false });
});

test('ordinary words made of hex letters stay usable', () => {
  assert.equal(candidates([item('div', { classes: ['feed'] })])[0].selector, '.feed');
  assert.equal(candidates([item('div', { classes: ['facade'] })])[0].selector, '.facade');
  assert.equal(candidates([item('div', { classes: ['2f8a1c'] })]).length, 1);
  assert.notEqual(candidates([item('div', { classes: ['2f8a1c'] })])[0].selector, '.2f8a1c');
});

test('rule 5: positional path to the nearest anchored ancestor, in document order', () => {
  const chain = [item('p', { nth: 3, of: 5 }), item('div', { nth: 2, of: 4, classes: ['md:flex'] }), item('div', { id: 'main-content' })];
  assert.deepEqual(candidates(chain), [{ selector: '#main-content > div:nth-child(2) > p:nth-child(3)', reusable: false }]);
  const deep = [{ tag: 'p', id: '', classes: [], nth: 4, of: 6, words: 1, attrs: {} },
    { tag: 'div', id: '', classes: [], nth: 3, of: 5, words: 1, attrs: {} },
    { tag: 'section', id: '', classes: [], nth: 2, of: 3, words: 1, attrs: {} },
    { tag: 'div', id: 'pageroot', classes: [], nth: 1, of: 1, words: 1, attrs: {} }];
  assert.deepEqual(candidates(deep), [{ selector: '#pageroot > section:nth-child(2) > div:nth-child(3) > p:nth-child(4)', reusable: false }]);
});

test('rule 5: without an anchor the steps still run outermost first', () => {
  const chain = [item('p', { nth: 2, of: 3 }), item('div', { nth: 1, of: 2 }), item('div', { nth: 1, of: 2 }), item('body', { nth: 2, of: 2 })];
  assert.deepEqual(candidates(chain), [{ selector: 'body:nth-child(2) > div:nth-child(1) > div:nth-child(1) > p:nth-child(2)', reusable: false }]);
});

test('at most three candidates, in order of preference', () => {
  const chain = [item('article', { id: 'post-123', classes: ['post'], attrs: { itemprop: 'articleBody' } }), item('div', { classes: ['entry'] })];
  assert.deepEqual(candidates(chain).map((c) => c.selector), ['[itemprop="articleBody"]', '.post', '.entry .post']);
});

test('duplicates are removed', () => {
  const dup = [{ tag: 'div', id: '', classes: ['post'], words: 1, attrs: {} }, { tag: 'div', id: '', classes: ['post'], words: 1, attrs: {} }];
  assert.deepEqual(candidates(dup).map((c) => c.selector), ['.post', '.post .post']);
});

test('an empty chain gives nothing', () => {
  assert.deepEqual(candidates([]), []);
  assert.deepEqual(candidates(), []);
});

test('a chain whose first item is body gives something sensible', () => {
  assert.deepEqual(candidates([item('body', { nth: 2, of: 2 })]), [{ selector: 'body:nth-child(2)', reusable: false }]);
  const withClass = candidates([item('body', { classes: ['template-index'] })]);
  assert.deepEqual(withClass[0], { selector: '.template-index', reusable: true });
});

test('cssIdent escapes what a selector cannot say bare', () => {
  assert.equal(cssIdent(''), null);
  assert.equal(cssIdent(null), null);
  assert.equal(cssIdent('post-body'), 'post-body');
  assert.equal(cssIdent('a b'), 'a\\ b');
  assert.equal(cssIdent('a"b'), 'a\\"b');
  assert.equal(cssIdent('a\\b'), 'a\\\\b');
  assert.equal(cssIdent('9lives'), '\\39 lives');
  assert.equal(cssIdent('-1abc'), '-\\31 abc');
  assert.equal(cssIdent('café'), 'caf\\é');
});

test('parses says whether a selector compiles', () => {
  assert.equal(parses('article .post-body', () => {}), true);
  assert.equal(parses('.post >>', () => { throw new Error('not a selector'); }), false);
});

test('parses defers empty and overlong selectors to the server without compiling', () => {
  let calls = 0;
  const compile = () => { calls++; };
  assert.equal(parses('', compile), true);
  assert.equal(parses('a'.repeat(501), compile), true);
  assert.equal(calls, 0);
  assert.equal(parses('article', compile), true);
  assert.equal(calls, 1);
});

test('the picker’s outline classes never become candidates', () => {
  const chain = [item('p', { classes: ['pp-article'] }), item('article'), item('main'), item('body')];
  const got = candidates(chain);
  assert.deepEqual(got[0], { selector: 'article p', reusable: true });
  assert.ok(got.every((c) => !c.selector.includes('pp-')));
});
