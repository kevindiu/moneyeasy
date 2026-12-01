import React, { useEffect, useState } from 'react';
import { Sparkles, Trash2, X } from 'lucide-react';
import { api } from '../api/client';
import type { Category, Transaction, TxType } from '../types';

export interface QuickAddInitialData {
  id?: string;
  tx_type?: TxType;
  amount?: number;
  currency?: string;
  merchant?: string;
  category_id?: string;
  payment_method?: string;
  occurred_at?: string;
  is_reconciled?: boolean;
  tags?: string[];
  note?: string;
}

interface QuickAddModalProps {
  open: boolean;
  mode: 'create' | 'edit' | 'rescue';
  initial?: QuickAddInitialData;
  categories: Category[];
  paymentMethods: string[];
  defaultCurrency: string;
  onClose: () => void;
  onSubmit: (data: {
    tx_type: TxType;
    amount: number;
    currency: string;
    merchant: string;
    category_id: string;
    payment_method: string;
    occurred_at: string;
    is_reconciled: boolean;
    tags: string[];
    note: string;
    create_rule?: boolean;
  }) => Promise<void>;
  onDelete?: (id: string) => Promise<void>;
}

function toLocalDateTimeInput(iso?: string): string {
  const d = iso ? new Date(iso) : new Date();
  if (Number.isNaN(d.getTime())) return toLocalDateTimeInput();
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export const QuickAddModal: React.FC<QuickAddModalProps> = ({
  open,
  mode,
  initial,
  categories,
  paymentMethods,
  defaultCurrency,
  onClose,
  onSubmit,
  onDelete,
}) => {
  const [txType, setTxType] = useState<TxType>('expense');
  const [amount, setAmount] = useState('');
  const [currency, setCurrency] = useState(defaultCurrency || 'USD');
  const [merchant, setMerchant] = useState('');
  const [categoryId, setCategoryId] = useState('');
  const [paymentMethod, setPaymentMethod] = useState('');
  const [occurredAt, setOccurredAt] = useState('');
  const [isReconciled, setIsReconciled] = useState(false);
  const [tagsText, setTagsText] = useState('');
  const [note, setNote] = useState('');
  const [createRule, setCreateRule] = useState(false);
  const [nlText, setNlText] = useState('');
  const [parsing, setParsing] = useState(false);
  const [parseMsg, setParseMsg] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    if (!open) return;
    setError('');
    setNlText('');
    setParseMsg('');
    setTxType(initial?.tx_type || 'expense');
    setAmount(initial?.amount && initial.amount > 0 ? String(initial.amount) : '');
    setCurrency(initial?.currency || defaultCurrency || 'USD');
    setMerchant(initial?.merchant || '');
    setCategoryId(initial?.category_id || categories[0]?.id || '');
    setPaymentMethod(initial?.payment_method || paymentMethods[0] || '');
    setOccurredAt(toLocalDateTimeInput(initial?.occurred_at));
    setIsReconciled(Boolean(initial?.is_reconciled));
    setTagsText((initial?.tags || []).join(', '));
    setNote(initial?.note || '');
    setCreateRule(false);
  }, [open, initial, categories, paymentMethods, defaultCurrency]);

  if (!open) return null;

  const title =
    mode === 'edit' ? '編輯交易' : mode === 'rescue' ? '補記事件為交易' : '手動記一筆數';

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const num = Number(amount);
    if (!num || num <= 0) {
      setError('請輸入大於 0 嘅金額');
      return;
    }
    setSaving(true);
    setError('');
    try {
      const isoDate = occurredAt ? new Date(occurredAt).toISOString() : new Date().toISOString();
      const parsedTags = tagsText
        .split(',')
        .map((s) => s.trim().replace(/^#/, ''))
        .filter(Boolean);
      await onSubmit({
        tx_type: txType,
        amount: num,
        currency: currency.trim().toUpperCase() || defaultCurrency || 'USD',
        merchant: merchant.trim(),
        category_id: categoryId,
        payment_method: paymentMethod.trim(),
        occurred_at: isoDate,
        is_reconciled: isReconciled,
        tags: parsedTags,
        note: note.trim(),
        create_rule: createRule,
      });
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : '儲存失敗');
    } finally {
      setSaving(false);
    }
  };

  const handleQuickParse = async () => {
    if (!nlText.trim()) return;
    setParsing(true);
    setParseMsg('');
    setError('');
    try {
      const res = await api.parseQuickText(nlText.trim());
      if (res.tx_type) setTxType(res.tx_type);
      if (res.amount > 0) setAmount(String(res.amount));
      if (res.currency) setCurrency(res.currency);
      if (res.merchant) setMerchant(res.merchant);
      if (res.category_id) setCategoryId(res.category_id);
      if (res.payment_method) setPaymentMethod(res.payment_method);
      if (res.occurred_at) setOccurredAt(toLocalDateTimeInput(res.occurred_at));
      setParseMsg(res.used_llm ? '✨ 已用 AI 解析並填好表格' : '⚡ 已按關鍵字快速填好表格');
    } catch (err) {
      setError(err instanceof Error ? err.message : '解析失敗');
    } finally {
      setParsing(false);
    }
  };

  const handleDelete = async () => {
    if (!initial?.id || !onDelete) return;
    if (!confirm('確定要刪除呢筆交易？')) return;
    setSaving(true);
    try {
      await onDelete(initial.id);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : '刪除失敗');
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-end sm:items-center justify-center bg-black/70 backdrop-blur-xs p-0 sm:p-4">
      <div className="w-full sm:max-w-lg bg-slate-900 border border-slate-800 rounded-t-2xl sm:rounded-2xl shadow-2xl max-h-[92vh] flex flex-col">
        <div className="flex items-center justify-between px-5 py-4 border-b border-slate-800">
          <h2 className="text-lg font-semibold text-white">{title}</h2>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-lg text-slate-400 hover:text-white hover:bg-slate-800"
          >
            <X className="w-5 h-5" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="p-5 space-y-4 overflow-y-auto">
          {error && (
            <div className="p-3 rounded-lg bg-red-500/15 border border-red-500/30 text-red-300 text-sm">
              {error}
            </div>
          )}

          {mode === 'create' && (
            <div className="p-3 rounded-xl bg-slate-950 border border-emerald-500/30 space-y-2">
              <div className="flex items-center gap-1.5 text-xs font-medium text-emerald-300">
                <Sparkles className="w-3.5 h-3.5" />
                一句話快速填表
              </div>
              <div className="flex gap-2">
                <input
                  type="text"
                  placeholder="例如：午餐 85 / 退款 200"
                  value={nlText}
                  onChange={(e) => setNlText(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault();
                      handleQuickParse();
                    }
                  }}
                  className="flex-1 px-3 py-1.5 rounded-lg bg-slate-900 border border-slate-700 text-sm text-white focus:outline-none focus:border-emerald-500"
                />
                <button
                  type="button"
                  disabled={parsing || !nlText.trim()}
                  onClick={handleQuickParse}
                  className="px-3 py-1.5 rounded-lg bg-emerald-500/20 text-emerald-300 hover:bg-emerald-500/30 text-xs font-medium border border-emerald-500/30 disabled:opacity-50"
                >
                  {parsing ? '解析中...' : '解析'}
                </button>
              </div>
              {parseMsg && <div className="text-[11px] text-emerald-400">{parseMsg}</div>}
            </div>
          )}

          {/* Transaction Type */}
          <div>
            <label className="block text-xs font-medium text-slate-400 mb-1.5">交易類型</label>
            <div className="grid grid-cols-4 gap-1.5">
              {(
                [
                  { id: 'expense', label: '💸 支出' },
                  { id: 'income', label: '💵 收入' },
                  { id: 'refund', label: '↩️ 退款' },
                  { id: 'transfer', label: '🔄 轉帳' },
                ] as const
              ).map((opt) => (
                <button
                  key={opt.id}
                  type="button"
                  onClick={() => setTxType(opt.id)}
                  className={`py-2 rounded-xl border text-xs font-medium transition ${
                    txType === opt.id
                      ? 'bg-emerald-500/20 border-emerald-500 text-emerald-300'
                      : 'bg-slate-950 border-slate-800 text-slate-300 hover:border-slate-700'
                  }`}
                >
                  {opt.label}
                </button>
              ))}
            </div>
          </div>

          {/* Amount + Currency */}
          <div className="flex gap-2">
            <div className="flex-1">
              <label className="block text-xs font-medium text-slate-400 mb-1">金額 *</label>
              <input
                type="number"
                inputMode="decimal"
                step="any"
                autoFocus
                placeholder="0"
                value={amount}
                onChange={(e) => setAmount(e.target.value)}
                className="w-full px-3.5 py-2.5 rounded-xl bg-slate-950 border border-slate-700 text-2xl font-bold text-emerald-400 focus:outline-none focus:border-emerald-500"
              />
            </div>
            <div className="w-24">
              <label className="block text-xs font-medium text-slate-400 mb-1">貨幣</label>
              <input
                type="text"
                value={currency}
                onChange={(e) => setCurrency(e.target.value.toUpperCase())}
                className="w-full px-3 py-2.5 rounded-xl bg-slate-950 border border-slate-700 text-base font-semibold text-center text-white focus:outline-none focus:border-emerald-500"
              />
            </div>
          </div>

          {/* Merchant */}
          <div>
            <label className="block text-xs font-medium text-slate-400 mb-1">商戶 / 項目</label>
            <input
              type="text"
              placeholder="例如：午餐 / 超市 / 薪金"
              value={merchant}
              onChange={(e) => setMerchant(e.target.value)}
              className="w-full px-3.5 py-2.5 rounded-xl bg-slate-950 border border-slate-700 text-white focus:outline-none focus:border-emerald-500"
            />
          </div>

          {/* Category Grid */}
          <div>
            <label className="block text-xs font-medium text-slate-400 mb-1.5">分類</label>
            <div className="grid grid-cols-3 gap-2">
              {categories.map((c) => {
                const active = categoryId === c.id;
                return (
                  <button
                    key={c.id}
                    type="button"
                    onClick={() => setCategoryId(c.id)}
                    className={`flex items-center gap-1.5 px-2.5 py-2 rounded-xl border text-left text-xs font-medium transition ${
                      active
                        ? 'bg-emerald-500/20 border-emerald-500 text-emerald-300'
                        : 'bg-slate-950 border-slate-800 text-slate-300 hover:border-slate-700'
                    }`}
                  >
                    <span className="text-base">{c.icon}</span>
                    <span className="truncate">{c.name}</span>
                  </button>
                );
              })}
            </div>
          </div>

          {/* Payment Method Pills */}
          <div>
            <label className="block text-xs font-medium text-slate-400 mb-1.5">付款方式</label>
            <div className="flex flex-wrap gap-1.5 mb-2">
              {paymentMethods.map((pm) => {
                const active = paymentMethod === pm;
                return (
                  <button
                    key={pm}
                    type="button"
                    onClick={() => setPaymentMethod(pm)}
                    className={`px-3 py-1.5 rounded-full text-xs font-medium border transition ${
                      active
                        ? 'bg-sky-500/20 border-sky-500 text-sky-300'
                        : 'bg-slate-950 border-slate-800 text-slate-400 hover:text-slate-200'
                    }`}
                  >
                    {pm}
                  </button>
                );
              })}
            </div>
            <input
              type="text"
              placeholder="或自訂付款方式"
              value={paymentMethod}
              onChange={(e) => setPaymentMethod(e.target.value)}
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-800 text-sm text-white focus:outline-none focus:border-emerald-500"
            />
          </div>

          {/* Tags */}
          <div>
            <label className="block text-xs font-medium text-slate-400 mb-1">
              標籤 Tags（逗號分隔，例如 travel, reimbursable）
            </label>
            <input
              type="text"
              placeholder="e.g. travel, business, split"
              value={tagsText}
              onChange={(e) => setTagsText(e.target.value)}
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white focus:outline-none focus:border-emerald-500"
            />
          </div>

          {/* Date/Time & Note */}
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-xs font-medium text-slate-400 mb-1">消費時間</label>
              <input
                type="datetime-local"
                value={occurredAt}
                onChange={(e) => setOccurredAt(e.target.value)}
                className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white focus:outline-none focus:border-emerald-500"
              />
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-400 mb-1">備註</label>
              <input
                type="text"
                placeholder="可留空"
                value={note}
                onChange={(e) => setNote(e.target.value)}
                className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white focus:outline-none focus:border-emerald-500"
              />
            </div>
          </div>

          {mode === 'edit' && (
            <label className="flex items-center gap-2 text-sm text-slate-300 cursor-pointer">
              <input
                type="checkbox"
                checked={isReconciled}
                onChange={(e) => setIsReconciled(e.target.checked)}
                className="rounded border-slate-700 bg-slate-950 text-emerald-500"
              />
              已對帳 (Reconciled)
            </label>
          )}

          {merchant.trim() && categoryId && (
            <label className="flex items-center gap-2 text-xs text-slate-400 cursor-pointer">
              <input
                type="checkbox"
                checked={createRule}
                onChange={(e) => setCreateRule(e.target.checked)}
                className="rounded border-slate-700 bg-slate-950 text-emerald-500"
              />
              同時記住「{merchant.trim()}」→ 此分類（自動建立商戶規則）
            </label>
          )}

          <div className="flex items-center justify-between gap-3 pt-2">
            {mode === 'edit' && initial?.id && onDelete ? (
              <button
                type="button"
                onClick={handleDelete}
                disabled={saving}
                className="flex items-center gap-1.5 px-3.5 py-2.5 rounded-xl bg-red-500/15 text-red-400 hover:bg-red-500/25 text-sm font-medium"
              >
                <Trash2 className="w-4 h-4" />
                刪除
              </button>
            ) : (
              <div />
            )}
            <div className="flex gap-2">
              <button
                type="button"
                onClick={onClose}
                className="px-4 py-2.5 rounded-xl bg-slate-800 text-slate-300 hover:bg-slate-700 text-sm font-medium"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={saving}
                className="px-5 py-2.5 rounded-xl bg-emerald-500 text-slate-950 hover:bg-emerald-400 font-semibold text-sm disabled:opacity-50"
              >
                {saving ? '儲存中...' : mode === 'edit' ? '更新' : '記帳'}
              </button>
            </div>
          </div>
        </form>
      </div>
    </div>
  );
};

export function txToInitial(tx: Transaction): QuickAddInitialData {
  return {
    id: tx.id,
    tx_type: tx.tx_type || 'expense',
    amount: tx.amount,
    currency: tx.currency,
    merchant: tx.merchant,
    category_id: tx.category_id,
    payment_method: tx.payment_method,
    occurred_at: tx.occurred_at,
    is_reconciled: tx.is_reconciled,
    tags: tx.tags || [],
    note: tx.note,
  };
}
