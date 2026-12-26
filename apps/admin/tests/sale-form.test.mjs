import { test } from 'node:test';
import assert from 'node:assert/strict';
import { buildSaleChoice } from '../sale-form.ts';

test('inherit leaves the supplier policy to the server', () => {
  assert.equal(buildSaleChoice('inherit', 'stale', 'NaN'), undefined);
});
test('bind only explicitly opts out, even with previous invalid input', () => {
  assert.deepEqual(buildSaleChoice('off', 'stale model', 'bad'), {
    Enabled: false, Models: '', Ratio: 1,
  });
});
test('auto CL normalizes models and preserves the selected multiplier', () => {
  assert.deepEqual(buildSaleChoice('auto', ' gpt-4o, gemini-2.5, gpt-4o ', '1.25'), {
    Enabled: true, Models: 'gpt-4o,gemini-2.5', Ratio: 1.25,
  });
  for (const ratio of ['0.01', '100', '1.0001']) {
    assert.equal(buildSaleChoice('auto', 'openai/gpt-4o:free', ratio).Ratio, Number(ratio));
  }
});
test('invalid model rules fail before an upstream API or OAuth request', () => {
  for (const models of ['', ' ', 'gpt-4o,', 'bad model', '/model', 'x'.repeat(129), Array.from({ length: 65 }, (_, i) => 'm' + i).join(',')]) {
    assert.throws(() => buildSaleChoice('auto', models, '1'), /有效托售模型/);
  }
});
test('invalid or over-precise multipliers cannot be submitted', () => {
  for (const ratio of ['', ' ', '0', '101', 'NaN', 'Infinity', '1.00001']) {
    assert.throws(() => buildSaleChoice('auto', 'gpt-4o', ratio), /定价倍率/);
  }
});
