import React, { useEffect, useState } from 'react';
import { Pencil, Play, Trash2 } from 'lucide-react';
import { api } from '../../api/client';
import { useI18n } from '../../i18n';
import type { RecurringRule, TxType } from '../../types';
import type { SettingsTabProps } from './types';

export const RecurringTab: React.FC<SettingsTabProps> = ({ settings, categories, flash, onRefreshAll }) => {
  const { tr } = useI18n();
  const [recurringRules, setRecurringRules] = useState<RecurringRule[]>([]);
  const [editingRecId, setEditingRecId] = useState<string | null>(null);
  const emptyRecForm = () => ({
    name: '',
    tx_type: 'expense' as TxType,
    amount: '',
    merchant: '',
    category_id: categories[0]?.id || '',
    payment_method: settings.general.payment_methods?.[0] || '',
    tags: '',
    note: '',
    frequency: 'monthly' as 'daily' | 'weekly' | 'monthly',
    day_of_week: 1,
    day_of_month: 1,
    next_run_date: new Date().toISOString().slice(0, 10),
  });
  const [newRec, setNewRec] = useState(emptyRecForm);

  const loadRecurring = async () => {
    const recs = await api.listRecurring();
    setRecurringRules(recs);
  };

  useEffect(() => {
    loadRecurring().catch(() => {});
  }, []);

  const saveRecurring = async (e: React.FormEvent) => {
    e.preventDefault();
    const amt = Number(newRec.amount);
    if (!newRec.name.trim() || !amt || amt <= 0) return;
    const nextRunDate = newRec.next_run_date || new Date().toISOString().slice(0, 10);
    const parsedDay = Number(nextRunDate.slice(8, 10));
    const derivedDayOfMonth = !Number.isNaN(parsedDay) && parsedDay >= 1 ? Math.min(31, parsedDay) : 1;
    const payload = {
      name: newRec.name.trim(),
      tx_type: newRec.tx_type,
      amount: amt,
      currency: settings.general.default_currency || 'USD',
      merchant: newRec.merchant.trim() || newRec.name.trim(),
      category_id: newRec.category_id,
      payment_method: newRec.payment_method.trim(),
      tags: newRec.tags.split(',').map((s) => s.trim().replace(/^#/, '')).filter(Boolean),
      note: newRec.note.trim(),
      frequency: newRec.frequency,
      day_of_week: Number(newRec.day_of_week) || 1,
      day_of_month: derivedDayOfMonth,
      next_run_date: nextRunDate,
    };
    if (editingRecId) {
      const cur = recurringRules.find((x) => x.id === editingRecId);
      await api.updateRecurring(editingRecId, { ...payload, enabled: cur?.enabled ?? true });
      setEditingRecId(null);
      flash(tr('✅ 已更新固定帳單', '✅ Recurring rule updated', '✅ 定期取引を更新しました'));
    } else {
      await api.createRecurring({ ...payload, enabled: true });
      flash(tr('✅ 已新增固定帳單', '✅ Recurring rule added', '✅ 定期取引を追加しました'));
    }
    setNewRec(emptyRecForm());
    await loadRecurring();
  };

  const startEditRecurring = (r: RecurringRule) => {
    setEditingRecId(r.id);
    setNewRec({
      name: r.name,
      tx_type: r.tx_type || 'expense',
      amount: String(r.amount),
      merchant: r.merchant || '',
      category_id: r.category_id || '',
      payment_method: r.payment_method || '',
      tags: (r.tags || []).join(', '),
      note: r.note || '',
      frequency: r.frequency || 'monthly',
      day_of_week: r.day_of_week || 1,
      day_of_month: r.day_of_month || 1,
      next_run_date: r.next_run_date || new Date().toISOString().slice(0, 10),
    });
  };

  const toggleRecurring = async (r: RecurringRule) => {
    await api.updateRecurring(r.id, { ...r, enabled: !r.enabled });
    await loadRecurring();
  };

  const deleteRecurring = async (id: string) => {
    await api.deleteRecurring(id);
    await loadRecurring();
  };

  const runRecurringNow = async () => {
    const res = await api.runRecurringNow();
    await loadRecurring();
    onRefreshAll();
    flash(tr(`🔁 已執行到期固定帳單：新增 ${res.created_count} 筆交易`, `🔁 Ran due recurring rules: created ${res.created_count} transaction(s)`, `🔁 期限到来分を実行：${res.created_count} 件作成しました`));
  };

  return (
    <div className="space-y-4">
      <form onSubmit={saveRecurring} className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
        <div className="flex items-center justify-between gap-2">
          <h2 className="text-sm font-semibold text-white">
            {editingRecId
              ? tr('編輯固定週期帳單 / 收入', 'Edit Recurring Rule', '定期取引を編集')
              : tr('新增固定週期帳單 / 定期收入', 'Add Recurring Bill / Income', '定期取引を追加')}
          </h2>
          <div className="flex items-center gap-2">
            {editingRecId && (
              <button
                type="button"
                onClick={() => {
                  setEditingRecId(null);
                  setNewRec(emptyRecForm());
                }}
                className="text-xs text-slate-400 hover:text-white"
              >
                {tr('取消編輯', 'Cancel Edit', '編集をキャンセル')}
              </button>
            )}
            <button
              type="button"
              onClick={runRecurringNow}
              className="flex items-center gap-1 px-3 py-1.5 rounded-xl bg-sky-500/20 border border-sky-500/30 text-sky-300 text-xs font-semibold hover:bg-sky-500/30"
            >
              <Play className="w-3.5 h-3.5" /> {tr('立即執行到期項目', 'Run Due Now', '期限到来分を今すぐ実行')}
            </button>
          </div>
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
          <input
            type="text"
            placeholder={tr('名稱 (e.g. 租屋 / 訂閱服務 / 每月出糧)', 'Name (e.g. Rent / Subscription / Salary)', '名称 (例: 家賃 / サブスク / 給与)')}
            value={newRec.name}
            onChange={(e) => setNewRec({ ...newRec, name: e.target.value })}
            className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
          <select
            value={newRec.tx_type}
            onChange={(e) => setNewRec({ ...newRec, tx_type: e.target.value as TxType })}
            className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          >
            <option value="expense">{tr('💸 固定支出', '💸 Recurring Expense', '💸 定期支出')}</option>
            <option value="income">{tr('💵 固定收入', '💵 Recurring Income', '💵 定期収入')}</option>
            <option value="transfer">{tr('🔄 固定轉帳', '🔄 Recurring Transfer', '🔄 定期振替')}</option>
          </select>
          <input
            type="number"
            step="any"
            placeholder={`${tr('金額', 'Amount', '金額')} (${settings.general.default_currency || 'USD'})`}
            value={newRec.amount}
            onChange={(e) => setNewRec({ ...newRec, amount: e.target.value })}
            className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-4 gap-2.5">
          <select
            value={newRec.category_id}
            onChange={(e) => setNewRec({ ...newRec, category_id: e.target.value })}
            className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          >
            <option value="">{tr('選擇分類', 'Select category', 'カテゴリを選択')}</option>
            {categories.map((c) => (
              <option key={c.id} value={c.id}>
                {c.icon} {c.name}
              </option>
            ))}
          </select>
          <input
            type="text"
            placeholder={tr('付款方式 (e.g. Credit Card)', 'Payment method (e.g. Credit Card)', '支払方法 (例: Credit Card)')}
            value={newRec.payment_method}
            onChange={(e) => setNewRec({ ...newRec, payment_method: e.target.value })}
            className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
          <select
            value={newRec.frequency}
            onChange={(e) => setNewRec({ ...newRec, frequency: e.target.value as 'daily' | 'weekly' | 'monthly' })}
            className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          >
            <option value="monthly">{tr('每月 (Monthly)', 'Monthly', '毎月')}</option>
            <option value="weekly">{tr('每週 (Weekly)', 'Weekly', '毎週')}</option>
            <option value="daily">{tr('每日 (Daily)', 'Daily', '毎日')}</option>
          </select>
          <input
            type="date"
            title={tr('下次執行日期', 'Next run date', '次回実行日')}
            value={newRec.next_run_date}
            onChange={(e) => setNewRec({ ...newRec, next_run_date: e.target.value })}
            className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
          <input
            type="text"
            placeholder={tr('標籤 Tags（逗號分隔，例如 subscription, fixed）', 'Tags (comma-separated, e.g. subscription, fixed)', 'タグ（カンマ区切り）')}
            value={newRec.tags}
            onChange={(e) => setNewRec({ ...newRec, tags: e.target.value })}
            className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
          <input
            type="text"
            placeholder={tr('備註 (選填)', 'Note (optional)', 'メモ (任意)')}
            value={newRec.note}
            onChange={(e) => setNewRec({ ...newRec, note: e.target.value })}
            className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
        </div>

        <button
          type="submit"
          className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400"
        >
          {editingRecId ? tr('儲存固定帳單修改', 'Save Recurring Rule', '定期取引を更新') : tr('新增固定帳單', 'Add Recurring Rule', '定期取引を追加')}
        </button>
      </form>

      <div className="rounded-2xl bg-slate-900 border border-slate-800 divide-y divide-slate-800">
        {recurringRules.length === 0 ? (
          <div className="p-6 text-center text-xs text-slate-500">{tr('尚未設定任何固定週期帳單', 'No recurring rules configured yet', '定期取引はまだ設定されていません')}</div>
        ) : (
          recurringRules.map((r) => (
            <div key={r.id} className="p-3.5 flex items-center justify-between gap-3">
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-sm font-semibold text-white">{r.name}</span>
                  <span className="px-2 py-0.5 rounded bg-slate-800 text-[11px] text-emerald-300">
                    {r.amount} {r.currency} · {r.tx_type}
                  </span>
                  <span className="px-2 py-0.5 rounded bg-slate-800 text-[11px] text-slate-300">
                    {r.frequency} · {tr('下次', 'Next', '次回')} {r.next_run_date}
                  </span>
                </div>
                {(r.tags || []).length > 0 && (
                  <div className="flex flex-wrap gap-1 mt-1">
                    {(r.tags || []).map((tg) => (
                      <span key={tg} className="text-[10px] px-1.5 py-0.5 rounded bg-purple-500/15 text-purple-300">
                        #{tg}
                      </span>
                    ))}
                  </div>
                )}
              </div>
              <div className="flex items-center gap-2 shrink-0">
                <button
                  onClick={() => startEditRecurring(r)}
                  title={tr('編輯', 'Edit', '編集')}
                  className="p-1.5 text-slate-400 hover:text-emerald-300"
                >
                  <Pencil className="w-4 h-4" />
                </button>
                <button
                  onClick={() => toggleRecurring(r)}
                  className={`px-2.5 py-1 rounded-lg text-xs font-medium ${
                    r.enabled ? 'bg-emerald-500/20 text-emerald-300' : 'bg-slate-800 text-slate-500'
                  }`}
                >
                  {r.enabled ? tr('啟用中', 'Enabled', '有効') : tr('已停用', 'Disabled', '無効')}
                </button>
                <button
                  onClick={() => deleteRecurring(r.id)}
                  className="p-1.5 text-slate-500 hover:text-red-400"
                >
                  <Trash2 className="w-4 h-4" />
                </button>
              </div>
            </div>
          ))
        )}
      </div>
    </div>
  );
};
