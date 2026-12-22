import type { DashboardPeriod, TxType } from '../types.ts';

export function formatLocalYMD(d: Date): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

export function shiftAnchor(anchor: string, period: DashboardPeriod, delta: number): string {
  const [y, m, d] = anchor.split('-').map(Number);
  const dt = new Date(y, (m || 1) - 1, d || 1);
  if (period === 'day') dt.setDate(dt.getDate() + delta);
  else if (period === 'week') dt.setDate(dt.getDate() + delta * 7);
  else if (period === 'year') dt.setFullYear(dt.getFullYear() + delta);
  else dt.setMonth(dt.getMonth() + delta);
  return formatLocalYMD(dt);
}

const ZERO_DECIMAL_CURRENCIES = new Set(['JPY', 'KRW', 'TWD', 'VND']);

export function formatMoney(amount: number, currency: string): string {
  const cur = (currency || 'USD').toUpperCase();
  try {
    return new Intl.NumberFormat(undefined, {
      style: 'currency',
      currency: cur,
      maximumFractionDigits: ZERO_DECIMAL_CURRENCIES.has(cur) ? 0 : 2,
    }).format(amount);
  } catch {
    return `${cur} ${amount.toLocaleString()}`;
  }
}

export function getTxTypeMeta(txType?: TxType, t?: (k: string) => string) {
  switch (txType) {
    case 'income':
      return {
        label: t ? t('tx.type.income') : '收入',
        badgeClass: 'bg-emerald-500/20 text-emerald-300',
        amountClass: 'text-emerald-400',
        prefix: '+',
      };
    case 'refund':
      return {
        label: t ? t('tx.type.refund') : '退款',
        badgeClass: 'bg-sky-500/20 text-sky-300',
        amountClass: 'text-sky-300',
        prefix: '+',
      };
    case 'transfer':
      return {
        label: t ? t('tx.type.transfer') : '轉帳',
        badgeClass: 'bg-slate-700 text-slate-300',
        amountClass: 'text-slate-400',
        prefix: '',
      };
    default:
      return {
        label: t ? t('tx.type.expense') : '支出',
        badgeClass: 'bg-slate-800 text-slate-300',
        amountClass: 'text-white',
        prefix: '',
      };
  }
}
