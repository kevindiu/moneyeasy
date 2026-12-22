import React, { useEffect, useState } from 'react';
import { ChevronDown, Sparkles, Trash2, X } from 'lucide-react';
import { api } from '../api/client';
import { useI18n } from '../i18n';
import type { Category, Transaction, TxType } from '../types';

export interface QuickAddInitialData {
  id?: string;
  tx_type?: TxType;
  amount?: number;
  currency?: string;
  merchant?: string;
  branch?: string;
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
  commonTags?: string[];
  defaultCurrency: string;
  onClose: () => void;
  onSubmit: (data: {
    tx_type: TxType;
    amount: number;
    currency: string;
    merchant: string;
    branch: string;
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
  commonTags = [],
  defaultCurrency,
  onClose,
  onSubmit,
  onDelete,
}) => {
  const { tr } = useI18n();
  const [txType, setTxType] = useState<TxType>('expense');
  const [amount, setAmount] = useState('');
  const [currency, setCurrency] = useState(defaultCurrency || 'USD');
  const [merchant, setMerchant] = useState('');
  const [branch, setBranch] = useState('');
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
  const [showMoreOptions, setShowMoreOptions] = useState(false);

  useEffect(() => {
    if (!open) return;
    setError('');
    setNlText('');
    setParseMsg('');
    setTxType(initial?.tx_type || 'expense');
    setAmount(initial?.amount && initial.amount > 0 ? String(initial.amount) : '');
    setCurrency(initial?.currency || defaultCurrency || 'USD');
    setMerchant(initial?.merchant || '');
    setBranch(initial?.branch || '');
    setCategoryId(initial?.category_id || categories[0]?.id || '');
    setPaymentMethod(initial?.payment_method || paymentMethods[0] || '');
    setOccurredAt(toLocalDateTimeInput(initial?.occurred_at));
    setIsReconciled(Boolean(initial?.is_reconciled));
    setTagsText((initial?.tags || []).join(', '));
    setNote(initial?.note || '');
    setCreateRule(false);
    setShowMoreOptions(mode !== 'create' || Boolean(initial?.note));
    // Only re-initialize when modal opens or switches target transaction/mode
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, mode, initial?.id]);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [open, onClose]);

  if (!open) return null;

  const title =
    mode === 'edit'
      ? tr('編輯交易', 'Edit Transaction', '取引を編集')
      : mode === 'rescue'
        ? tr('補記事件為交易', 'Rescue Event as Transaction', 'イベントを取引として記帳')
        : tr('手動記一筆數', 'Add Transaction', '取引を追加');

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const num = Number(amount);
    if (!num || num <= 0) {
      setError(tr('請輸入大於 0 嘅金額', 'Please enter an amount greater than 0', '0より大きい金額を入力してください'));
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
        branch: branch.trim(),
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
      if (res.branch !== undefined) setBranch(res.branch);
      if (res.category_id) setCategoryId(res.category_id);
      if (res.payment_method) setPaymentMethod(res.payment_method);
      if (res.occurred_at) setOccurredAt(toLocalDateTimeInput(res.occurred_at));
      if (res.tags && res.tags.length > 0) {
        const cur = tagsText.split(',').map((s) => s.trim().replace(/^#/, '')).filter(Boolean);
        const merged = Array.from(new Set([...cur, ...res.tags.map((s) => s.trim().replace(/^#/, '')).filter(Boolean)]));
        setTagsText(merged.join(', '));
      }
      setParseMsg(
        res.used_llm
          ? tr('✨ 已用 AI 解析並填好表格', '✨ Parsed and filled with AI', '✨ AIで解析して入力しました')
          : tr('⚡ 已按關鍵字快速填好表格', '⚡ Filled with quick keyword parser', '⚡ キーワード解析で入力しました'),
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : tr('解析失敗', 'Parse failed', '解析に失敗しました'));
    } finally {
      setParsing(false);
    }
  };

  const handleDelete = async () => {
    if (!initial?.id || !onDelete) return;
    if (!confirm(tr('確定要刪除呢筆交易？', 'Delete this transaction?', 'この取引を削除しますか？'))) return;
    setSaving(true);
    try {
      await onDelete(initial.id);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : tr('刪除失敗', 'Delete failed', '削除に失敗しました'));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={title}
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
      className="fixed inset-0 z-50 flex items-end sm:items-center justify-center bg-black/70 backdrop-blur-xs p-0 sm:p-4"
    >
      <div className="w-full sm:max-w-lg bg-slate-900 border border-slate-800 rounded-t-2xl sm:rounded-2xl shadow-2xl max-h-[92vh] flex flex-col overflow-hidden">
        <div className="flex items-center justify-between px-5 py-3.5 border-b border-slate-800 shrink-0">
          <h2 className="text-base sm:text-lg font-semibold text-white">{title}</h2>
          <button
            type="button"
            aria-label={tr('關閉', 'Close', '閉じる')}
            onClick={onClose}
            className="p-1.5 rounded-lg text-slate-400 hover:text-white hover:bg-slate-800"
          >
            <X className="w-5 h-5" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="flex flex-col flex-1 min-h-0">
          <div className="p-5 space-y-4 overflow-y-auto flex-1">
          {error && (
            <div className="p-3 rounded-xl bg-red-500/15 border border-red-500/30 text-red-300 text-sm">
              {error}
            </div>
          )}

          {mode === 'create' && (
            <div className="p-3 rounded-xl bg-slate-950 border border-emerald-500/30 space-y-2">
              <div className="flex items-center gap-1.5 text-xs font-medium text-emerald-300">
                <Sparkles className="w-3.5 h-3.5" />
                {tr('一句話快速填表', 'Quick Natural Language Fill', '自然言語でクイック入力')}
              </div>
              <div className="flex gap-2">
                <input
                  type="text"
                  placeholder={tr('例如：午餐 85 / 退款 200', 'e.g. Coffee 6.50 / Refund 20', '例：ランチ 1200 / 返金 500')}
                  value={nlText}
                  onChange={(e) => setNlText(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault();
                      handleQuickParse();
                    }
                  }}
                  className="flex-1 px-3 py-1.5 rounded-xl bg-slate-900 border border-slate-700 text-sm text-white focus:outline-none focus:border-emerald-500"
                />
                <button
                  type="button"
                  disabled={parsing || !nlText.trim()}
                  onClick={handleQuickParse}
                  className="px-3 py-1.5 rounded-lg bg-emerald-500/20 text-emerald-300 hover:bg-emerald-500/30 text-xs font-medium border border-emerald-500/30 disabled:opacity-50"
                >
                  {parsing ? tr('解析中...', 'Parsing...', '解析中...') : tr('解析', 'Parse', '解析')}
                </button>
              </div>
              {parseMsg && <div className="text-[11px] text-emerald-400">{parseMsg}</div>}
            </div>
          )}

          {/* Transaction Type */}
          <div>
            <label className="block text-xs font-medium text-slate-400 mb-1.5">{tr('交易類型', 'Type', '取引タイプ')}</label>
            <div className="grid grid-cols-4 gap-1.5">
              {(
                [
                  { id: 'expense', label: tr('💸 支出', '💸 Expense', '💸 支出') },
                  { id: 'income', label: tr('💵 收入', '💵 Income', '💵 収入') },
                  { id: 'refund', label: tr('↩️ 退款', '↩️ Refund', '↩️ 返金') },
                  { id: 'transfer', label: tr('🔄 轉帳', '🔄 Transfer', '🔄 振替') },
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

          {/* Amount (single-currency focused with inline currency badge) */}
          <div>
            <label className="block text-xs font-medium text-slate-400 mb-1">{tr('金額 *', 'Amount *', '金額 *')}</label>
            <div className="relative flex items-center">
              <span className="absolute left-3.5 px-2 py-0.5 rounded-md bg-slate-800 border border-slate-700 text-xs font-semibold text-slate-300 select-none">
                {currency || defaultCurrency || 'USD'}
              </span>
              <input
                type="number"
                inputMode="decimal"
                step="any"
                autoFocus
                placeholder="0"
                value={amount}
                onChange={(e) => setAmount(e.target.value)}
                className="w-full pl-18 pr-3.5 py-2.5 rounded-xl bg-slate-950 border border-slate-700 text-2xl font-bold text-emerald-400 tabular-nums focus:outline-none focus:border-emerald-500"
              />
            </div>
          </div>

          {/* Merchant & Branch */}
          <div className="grid grid-cols-1 sm:grid-cols-5 gap-2.5">
            <div className="sm:col-span-3">
              <label className="block text-xs font-medium text-slate-400 mb-1">{tr('商戶 / 項目', 'Merchant / Item', '店舗 / 項目')}</label>
              <input
                type="text"
                placeholder={tr('例如：7-Eleven / 午餐 / 超市', 'e.g. 7-Eleven / Coffee / Groceries', '例：セブン-イレブン / ランチ')}
                value={merchant}
                onChange={(e) => setMerchant(e.target.value)}
                className="w-full px-3.5 py-2.5 rounded-xl bg-slate-950 border border-slate-700 text-white focus:outline-none focus:border-emerald-500"
              />
            </div>
            <div className="sm:col-span-2">
              <label className="block text-xs font-medium text-slate-400 mb-1">{tr('分店（選填）', 'Branch (optional)', '支店（任意）')}</label>
              <input
                type="text"
                placeholder={tr('例如：旺角店', 'e.g. Central', '例：渋谷店')}
                value={branch}
                onChange={(e) => setBranch(e.target.value)}
                className="w-full px-3.5 py-2.5 rounded-xl bg-slate-950 border border-slate-700 text-white focus:outline-none focus:border-emerald-500"
              />
            </div>
          </div>

          {/* Category Grid */}
          <div>
            <label className="block text-xs font-medium text-slate-400 mb-1.5">{tr('分類', 'Category', 'カテゴリ')}</label>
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
            <label className="block text-xs font-medium text-slate-400 mb-1.5">{tr('付款方式', 'Payment Method', '支払方法')}</label>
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
              placeholder={tr('或自訂付款方式', 'Or custom payment method', 'またはカスタム支払方法')}
              value={paymentMethod}
              onChange={(e) => setPaymentMethod(e.target.value)}
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white focus:outline-none focus:border-emerald-500"
            />
          </div>

          {/* Tags */}
          <div>
            <label className="block text-xs font-medium text-slate-400 mb-1">
              {tr('標籤 Tags（逗號分隔，例如 travel, reimbursable）', 'Tags (comma-separated, e.g. travel, reimbursable)', 'タグ（カンマ区切り、例: travel, business）')}
            </label>
            {commonTags.length > 0 && (
              <div className="flex flex-wrap gap-1.5 mb-2">
                {commonTags.map((tag) => {
                  const currentTags = tagsText
                    .split(',')
                    .map((s) => s.trim())
                    .filter(Boolean);
                  const active = currentTags.some((t) => t.toLowerCase() === tag.toLowerCase());
                  return (
                    <button
                      key={tag}
                      type="button"
                      onClick={() => {
                        const next = active
                          ? currentTags.filter((t) => t.toLowerCase() !== tag.toLowerCase())
                          : [...currentTags, tag];
                        setTagsText(next.join(', '));
                      }}
                      className={`px-2.5 py-0.5 rounded-full text-xs border transition ${
                        active
                          ? 'bg-sky-500/20 border-sky-400 text-sky-300'
                          : 'bg-slate-950 border-slate-800 text-slate-400 hover:border-slate-700'
                      }`}
                    >
                      #{tag}
                    </button>
                  );
                })}
              </div>
            )}
            <input
              type="text"
              placeholder="e.g. travel, business, split"
              value={tagsText}
              onChange={(e) => setTagsText(e.target.value)}
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white focus:outline-none focus:border-emerald-500"
            />
          </div>

          {/* Collapsible Date/Time & Note */}
          <div className="pt-1">
            <button
              type="button"
              onClick={() => setShowMoreOptions((v) => !v)}
              className="flex items-center gap-1.5 text-xs font-medium text-slate-400 hover:text-slate-200 transition"
            >
              <ChevronDown className={`w-3.5 h-3.5 transition-transform ${showMoreOptions ? 'rotate-180' : ''}`} />
              {tr('更多選項（時間・備註）', 'More options (Date & Note)', '詳細オプション（日時・メモ）')}
            </button>
            {showMoreOptions && (
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 mt-2.5">
                <div>
                  <label className="block text-xs font-medium text-slate-400 mb-1">{tr('消費時間', 'Date & Time', '日時')}</label>
                  <input
                    type="datetime-local"
                    value={occurredAt}
                    onChange={(e) => setOccurredAt(e.target.value)}
                    className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white focus:outline-none focus:border-emerald-500"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium text-slate-400 mb-1">{tr('備註', 'Note', 'メモ')}</label>
                  <input
                    type="text"
                    placeholder={tr('可留空', 'Optional', '任意')}
                    value={note}
                    onChange={(e) => setNote(e.target.value)}
                    className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white focus:outline-none focus:border-emerald-500"
                  />
                </div>
              </div>
            )}
          </div>

          {mode === 'edit' && (
            <label className="flex items-center gap-2 text-sm text-slate-300 cursor-pointer">
              <input
                type="checkbox"
                checked={isReconciled}
                onChange={(e) => setIsReconciled(e.target.checked)}
                className="rounded border-slate-700 bg-slate-950 text-emerald-500"
              />
              {tr('已對帳 (Reconciled)', 'Reconciled', '照合済み')}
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
              {tr(
                `同時記住「${merchant.trim()}」→ 此分類（自動建立商戶規則）`,
                `Remember "${merchant.trim()}" → this category (create auto-categorize rule)`,
                `「${merchant.trim()}」→ このカテゴリを記憶（自動分類ルールを作成）`,
              )}
            </label>
          )}
          </div>

          <div className="flex items-center justify-between gap-3 px-5 py-3.5 border-t border-slate-800 bg-slate-900 shrink-0 pb-safe">
            {mode === 'edit' && initial?.id && onDelete ? (
              <button
                type="button"
                onClick={handleDelete}
                disabled={saving}
                className="flex items-center gap-1.5 px-3.5 py-2.5 rounded-xl bg-red-500/15 text-red-400 hover:bg-red-500/25 text-sm font-medium"
              >
                <Trash2 className="w-4 h-4" />
                {tr('刪除', 'Delete', '削除')}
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
                {tr('取消', 'Cancel', 'キャンセル')}
              </button>
              <button
                type="submit"
                disabled={saving}
                className="px-5 py-2.5 rounded-xl bg-emerald-500 text-slate-950 hover:bg-emerald-400 font-semibold text-sm disabled:opacity-50"
              >
                {saving
                  ? tr('儲存中...', 'Saving...', '保存中...')
                  : mode === 'edit'
                    ? tr('更新', 'Update', '更新')
                    : tr('記帳', 'Save', '保存')}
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
    branch: tx.branch || '',
    category_id: tx.category_id,
    payment_method: tx.payment_method,
    occurred_at: tx.occurred_at,
    is_reconciled: tx.is_reconciled,
    tags: tx.tags || [],
    note: tx.note,
  };
}
