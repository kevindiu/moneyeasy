import React, { useEffect, useState } from 'react';
import { Pencil, Trash2 } from 'lucide-react';
import { api } from '../../api/client';
import { useI18n } from '../../i18n';
import type { CSVProfile } from '../../types';
import type { SettingsTabProps } from './types';

export const CSVProfilesTab: React.FC<SettingsTabProps> = ({ settings, flash }) => {
  const { tr } = useI18n();
  const [csvProfiles, setCsvProfiles] = useState<CSVProfile[]>([]);
  const [editingCSVId, setEditingCSVId] = useState<string | null>(null);
  const emptyCSVForm = (): Partial<CSVProfile> => ({
    name: '',
    encoding: 'auto',
    delimiter: ',',
    skip_rows: 0,
    date_column: '',
    merchant_column: '',
    amount_column: '',
    type_column: '',
    expense_type_values: '',
    currency: settings.general.default_currency || 'USD',
    payment_method: '',
    sign_mode: 'positive_expense',
  });
  const [newCSV, setNewCSV] = useState<Partial<CSVProfile>>(emptyCSVForm);

  const loadProfiles = async () => {
    setCsvProfiles(await api.listCSVProfiles());
  };

  useEffect(() => {
    loadProfiles().catch(() => {});
  }, []);

  const addCSVProfile = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newCSV.name?.trim() || !newCSV.date_column?.trim() || !newCSV.amount_column?.trim()) return;
    if (editingCSVId) {
      await api.updateCSVProfile(editingCSVId, newCSV);
      setEditingCSVId(null);
      flash(tr('✅ 已更新 CSV Profile', '✅ CSV template updated', '✅ CSVテンプレートを更新しました'));
    } else {
      await api.createCSVProfile(newCSV);
      flash(tr('✅ 已新增 CSV Profile', '✅ CSV template added', '✅ CSVテンプレートを追加しました'));
    }
    setNewCSV(emptyCSVForm());
    await loadProfiles();
  };

  const startEditCSVProfile = (p: CSVProfile) => {
    setEditingCSVId(p.id);
    setNewCSV({
      name: p.name,
      encoding: p.encoding || 'auto',
      delimiter: p.delimiter || ',',
      skip_rows: p.skip_rows || 0,
      date_column: p.date_column || '',
      merchant_column: p.merchant_column || '',
      amount_column: p.amount_column || '',
      type_column: p.type_column || '',
      expense_type_values: p.expense_type_values || '',
      currency: p.currency || settings.general.default_currency || 'USD',
      payment_method: p.payment_method || '',
      sign_mode: p.sign_mode || 'positive_expense',
    });
  };

  const cancelEditCSVProfile = () => {
    setEditingCSVId(null);
    setNewCSV(emptyCSVForm());
  };

  const deleteCSVProfile = async (id: string) => {
    if (!confirm(tr('確定刪除此 CSV 範本？', 'Delete this CSV profile?', 'このCSVテンプレートを削除しますか？'))) return;
    await api.deleteCSVProfile(id);
    await loadProfiles();
  };

  return (
    <div className="space-y-4">
      <div className="p-3 rounded-xl bg-sky-500/10 border border-sky-500/25 text-xs text-sky-200">
        {tr(
          '💡 喺「CSV 匯入」頁直接上傳任何 CSV 檔案已經會自動識別欄位（日期 / 商戶 / 金額）；只有當你需要固定覆寫特定銀行嘅跳過行數、編碼或付款方式時，先需要喺呢度建立自訂範本。',
          '💡 Uploading any CSV on the CSV Import page already auto-detects columns (date / merchant / amount). Only create custom templates here if you need fixed skip rows, encoding, or payment method overrides.',
          '💡 CSV取込ページでは列（日付・店舗・金額）を自動検出します。固定のスキップ行数や文字コードを指定したい場合のみテンプレートを作成してください。',
        )}
      </div>
      <form onSubmit={addCSVProfile} className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
        <div className="flex items-center justify-between gap-2">
          <h2 className="text-sm font-semibold text-white">
            {editingCSVId ? tr('編輯 CSV Profile', 'Edit CSV Template', 'CSVテンプレートを編集') : tr('新增自訂 CSV 格式 (Profile)', 'Add Custom CSV Template', 'カスタムCSVテンプレートを追加')}
          </h2>
          {editingCSVId && (
            <button type="button" onClick={cancelEditCSVProfile} className="text-xs text-slate-400 hover:text-white">
              {tr('取消編輯', 'Cancel Edit', '編集をキャンセル')}
            </button>
          )}
        </div>
        <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
          <input
            type="text"
            placeholder={tr('格式名稱 (e.g. 銀行 / 信用卡 CSV)', 'Template name (e.g. Bank / Card CSV)', 'テンプレート名 (例: 銀行・カード CSV)')}
            value={newCSV.name || ''}
            onChange={(e) => setNewCSV({ ...newCSV, name: e.target.value })}
            className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
          <select
            value={newCSV.encoding || 'auto'}
            onChange={(e) => setNewCSV({ ...newCSV, encoding: e.target.value as CSVProfile['encoding'] })}
            className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          >
            <option value="auto">{tr('編碼自動偵測 (UTF-8 / Shift-JIS)', 'Auto-detect encoding (UTF-8 / Shift-JIS)', '文字コード自動検出')}</option>
            <option value="utf-8">UTF-8</option>
            <option value="shift-jis">Shift-JIS</option>
          </select>
          <select
            value={newCSV.sign_mode || 'positive_expense'}
            onChange={(e) => setNewCSV({ ...newCSV, sign_mode: e.target.value as CSVProfile['sign_mode'] })}
            className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          >
            <option value="positive_expense">{tr('正數代表支出', 'Positive = Expense', '正数＝支出')}</option>
            <option value="negative_expense">{tr('負數代表支出', 'Negative = Expense', '負数＝支出')}</option>
          </select>
        </div>
        <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
          <input
            type="text"
            placeholder={tr('日期欄名或索引 (e.g. Date 或 0)', 'Date column name or index (e.g. Date or 0)', '日付列名またはインデックス')}
            value={newCSV.date_column || ''}
            onChange={(e) => setNewCSV({ ...newCSV, date_column: e.target.value })}
            className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
          <input
            type="text"
            placeholder={tr('商戶欄名或索引 (e.g. Merchant 或 1)', 'Merchant column name or index (e.g. Merchant or 1)', '店舗列名またはインデックス')}
            value={newCSV.merchant_column || ''}
            onChange={(e) => setNewCSV({ ...newCSV, merchant_column: e.target.value })}
            className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
          <input
            type="text"
            placeholder={tr('金額欄名或索引 (e.g. Amount 或 2)', 'Amount column name or index (e.g. Amount or 2)', '金額列名またはインデックス')}
            value={newCSV.amount_column || ''}
            onChange={(e) => setNewCSV({ ...newCSV, amount_column: e.target.value })}
            className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
        </div>
        <div className="grid grid-cols-1 sm:grid-cols-4 gap-2.5">
          <input
            type="text"
            placeholder={tr('類型欄名 (可留空)', 'Type column (optional)', '種別列 (任意)')}
            value={newCSV.type_column || ''}
            onChange={(e) => setNewCSV({ ...newCSV, type_column: e.target.value })}
            className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
          <input
            type="text"
            placeholder={tr('有效支出類型 (e.g. Debit / Payment)', 'Expense type values (e.g. Debit)', '支出とみなす種別値')}
            value={newCSV.expense_type_values || ''}
            onChange={(e) => setNewCSV({ ...newCSV, expense_type_values: e.target.value })}
            className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
          <input
            type="text"
            placeholder={tr('付款方式 (e.g. Credit Card)', 'Payment method (e.g. Credit Card)', '支払方法')}
            value={newCSV.payment_method || ''}
            onChange={(e) => setNewCSV({ ...newCSV, payment_method: e.target.value })}
            className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
          <input
            type="number"
            min={0}
            placeholder={tr('跳過開頭行數', 'Skip top rows', '先頭スキップ行数')}
            value={newCSV.skip_rows || 0}
            onChange={(e) => setNewCSV({ ...newCSV, skip_rows: Number(e.target.value) })}
            className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
        </div>
        <div className="flex items-center gap-2">
          <button
            type="submit"
            className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400"
          >
            {editingCSVId ? tr('儲存 Profile 修改', 'Save Template', 'テンプレートを更新') : tr('新增 CSV Profile', 'Add CSV Template', 'テンプレートを追加')}
          </button>
          {editingCSVId && (
            <button
              type="button"
              onClick={cancelEditCSVProfile}
              className="px-3 py-2 rounded-xl bg-slate-800 text-slate-300 text-xs hover:bg-slate-700"
            >
              {tr('取消', 'Cancel', 'キャンセル')}
            </button>
          )}
        </div>
      </form>

      <div className="rounded-2xl bg-slate-900 border border-slate-800 divide-y divide-slate-800">
        {csvProfiles.map((p) => (
          <div key={p.id} className="p-3.5 flex items-center justify-between gap-2">
            <div className="min-w-0">
              <div className="text-sm font-semibold text-white">{p.name}</div>
              <div className="text-xs text-slate-400 mt-0.5">
                {tr('日期', 'Date', '日付')}: {p.date_column} · {tr('商戶', 'Merchant', '店舗')}: {p.merchant_column} · {tr('金額', 'Amount', '金額')}: {p.amount_column} ·{' '}
                {p.encoding} · {p.payment_method || p.currency}
              </div>
            </div>
            <div className="flex items-center gap-1 shrink-0">
              <button
                onClick={() => startEditCSVProfile(p)}
                title={tr('編輯 Profile', 'Edit template', '編集')}
                className="p-1.5 text-slate-400 hover:text-emerald-300"
              >
                <Pencil className="w-4 h-4" />
              </button>
              <button onClick={() => deleteCSVProfile(p.id)} className="p-1.5 text-slate-500 hover:text-red-400">
                <Trash2 className="w-4 h-4" />
              </button>
            </div>
          </div>
        ))}
      </div>
    </div>
  );
};
