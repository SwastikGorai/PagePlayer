import test from 'node:test';
import assert from 'node:assert/strict';
import { chunkify, fnv, sentences } from './assets/playground.js';

test('abbreviations do not split sentences', () => {
  assert.deepEqual(sentences('Dr. Kokoro is not real. The U.S. spelling holds. Done.'), ['Dr. Kokoro is not real.', 'The U.S. spelling holds.', 'Done.']);
});

test('first sentence is its own chunk and chunks stay inside a paragraph', () => {
  const long = 'A sentence that runs for a while to fill the chunk up. '.repeat(8).trim();
  const [first, second] = chunkify(['One. Two. Three.', long]);
  assert.deepEqual(first, ['One.', 'Two. Three.']);
  assert.ok(second.length > 1 && second.every((c) => c.length <= 300));
});

test('editing one paragraph changes only its keys', () => {
  const keys = (texts) => chunkify(texts).map((p) => p.map((c) => fnv('af_heart|' + c)));
  const before = keys(['One. Two.', 'Alpha beta.', 'Gamma delta.']);
  const after = keys(['One. Two.', 'Alpha BETA.', 'Gamma delta.']);
  assert.deepEqual(after[0], before[0]);
  assert.notDeepEqual(after[1], before[1]);
  assert.deepEqual(after[2], before[2]);
  assert.equal(fnv(''), '811c9dc5');
});
