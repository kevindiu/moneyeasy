import React, { useEffect, useState } from 'react';
import { api } from '../../api/client';
import { useI18n } from '../../i18n';
import type { SettingsTabProps } from './types';

export const DedupTab: React.FC<SettingsTabProps> = ({ settings, flash, onRefreshAll }) => {
  const { tr } = useI18n();
  const [dedup, setDedup] = useState(settings.dedup);

  useEffect(() => {
    setDedup(settings.dedup);
  }, [settings.dedup]);

  const saveDedup = async (e: React.FormEvent) => {
    e.preventDefault();
    await api.updateDedupSettings({
      ...dedup,
      event_retention_days: Math.max(0, Number(dedup.event_retention_days) || 0),
    });
    onRefreshAll();
    flash(tr('✅ 已儲存去重及保留設定', '✅ Dedup & retention settings saved', '✅ 重複検知・保持設定を保存しました'));
  };

  return (
    <form
      onSubmit={saveDedup}
      className="p-5 rounded-2xl bg-slate-900 border border-slate-800 space-y-4"
    >
      <h2 className="text-sm font-semibold text-white">{tr('跨來源去重偵測參數', 'Cross-Source Deduplication', 'クロスソース重複検知設定')}</h2>
      <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
        <div>
          <label className="block text-xs text-slate-400 mb-1">{tr('Push / Email 去重時間窗（分鐘）', 'Push / Email Dedup Window (minutes)', 'Push / メール重複判定ウィンドウ（分）')}</label>
          <input
            type="number"
            min={1}
            value={dedup.push_email_window_minutes}
            onChange={(e) => setDedup({ ...dedup, push_email_window_minutes: Number(e.target.value) })}
            className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
        </div>
        <div>
          <label className="block text-xs text-slate-400 mb-1">{tr('CSV 對數日期容差（日）', 'CSV Reconcile Date Tolerance (days)', 'CSV照合の日付許容範囲（日）')}</label>
          <input
            type="number"
            min={0}
            value={dedup.csv_window_days}
            onChange={(e) => setDedup({ ...dedup, csv_window_days: Number(e.target.value) })}
            className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
        </div>
        <div>
          <label className="block text-xs text-slate-400 mb-1">{tr('事件匣自動保留天數 (0 = 永久保留)', 'Event Retention Days (0 = Keep forever)', '受信イベント保持日数 (0 = 無期限)')}</label>
          <input
            type="number"
            min={0}
            value={dedup.event_retention_days ?? 0}
            onChange={(e) => setDedup({ ...dedup, event_retention_days: Math.max(0, Number(e.target.value) || 0) })}
            className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
          <p className="text-[11px] text-slate-500 mt-1">
            {tr('僅清理已處理紀錄，不會刪除「待確認」事件', 'Only prunes processed events; never deletes Needs Review items', '処理済みイベントのみ削除し、要確認は保持します')}
          </p>
        </div>
      </div>
      <label className="flex items-center gap-2 text-sm text-slate-300">
        <input
          type="checkbox"
          checked={dedup.enable_fuzzy_merchant}
          onChange={(e) => setDedup({ ...dedup, enable_fuzzy_merchant: e.target.checked })}
        />
        {tr('啟用同金額同貨幣時間窗內自動判定重覆', 'Auto-detect duplicates with same amount & currency within window', '時間枠内の同額・同通貨を自動で重複判定する')}
      </label>
      <button
        type="submit"
        className="px-4 py-2 rounded-xl bg-emerald-500 hover:bg-emerald-400 text-slate-950 font-semibold text-xs transition"
      >
        {tr('儲存去重設定', 'Save Dedup Settings', '重複検知設定を保存')}
      </button>
    </form>
  );
};
