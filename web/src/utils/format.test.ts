import assert from 'node:assert/strict';
import test from 'node:test';
import { formatMoney, getTxTypeMeta, shiftAnchor } from './format.ts';

test('formatMoney formats zero-decimal and two-decimal currencies', () => {
  const jpy = formatMoney(1234.56, 'jpy');
  assert.ok(!jpy.includes('.'), `expected JPY without decimals, got ${jpy}`);
  assert.match(jpy, /1,235/);

  const usd = formatMoney(12.5, 'USD');
  assert.match(usd, /12\.5/);

  const hkd = formatMoney(98.765, 'hkd');
  assert.match(hkd, /98\.77/);

  const fallback = formatMoney(42, 'INVALID_CUR');
  assert.equal(fallback, 'INVALID_CUR 42');
});

test('shiftAnchor handles day, week, month, and year boundaries', () => {
  assert.equal(shiftAnchor('2026-01-31', 'day', 1), '2026-02-01');
  assert.equal(shiftAnchor('2026-03-01', 'day', -1), '2026-02-28');
  assert.equal(shiftAnchor('2026-02-25', 'week', 1), '2026-03-04');
  assert.equal(shiftAnchor('2026-01-15', 'month', 1), '2026-02-15');
  assert.equal(shiftAnchor('2026-12-10', 'month', 1), '2027-01-10');
  assert.equal(shiftAnchor('2026-01-10', 'month', -1), '2025-12-10');
  assert.equal(shiftAnchor('2024-05-20', 'year', 2), '2026-05-20');
});

test('getTxTypeMeta returns expected labels, prefixes, and fallback', () => {
  const income = getTxTypeMeta('income');
  assert.equal(income.prefix, '+');
  assert.equal(income.label, '收入');

  const refund = getTxTypeMeta('refund');
  assert.equal(refund.prefix, '+');
  assert.equal(refund.label, '退款');

  const transfer = getTxTypeMeta('transfer');
  assert.equal(transfer.prefix, '');
  assert.equal(transfer.label, '轉帳');

  const expense = getTxTypeMeta(undefined, (k) => `t:${k}`);
  assert.equal(expense.prefix, '');
  assert.equal(expense.label, 't:tx.type.expense');
});
