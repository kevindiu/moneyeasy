import React, { useEffect, useState } from 'react';
import { ChevronDown, RotateCcw } from 'lucide-react';
import { api } from '../../api/client';
import { ReportCard } from '../../components/ReportCard';
import { useI18n } from '../../i18n';
import type { NotificationChannel, ReportData, ReportScheduleConfig, ReportSettings } from '../../types';
import type { SettingsTabProps } from './types';

interface ReportsTabProps extends SettingsTabProps {
  onOpenNotify: () => void;
}

const defaultSchedule = (time: string, useAI: boolean): ReportScheduleConfig => ({
  enabled: false,
  time,
  day_of_week: 0,
  day_of_month: 1,
  use_ai_summary: useAI,
  channel_ids: [],
});

export const ReportsTab: React.FC<ReportsTabProps> = ({ settings, categories, flash, onRefreshAll, onOpenNotify }) => {
  const { tr } = useI18n();
  const [channels, setChannels] = useState<NotificationChannel[]>([]);
  const [reportCfg, setReportCfg] = useState<ReportSettings>(
    settings.reports || {
      daily: defaultSchedule('22:00', false),
      weekly: defaultSchedule('21:00', true),
      monthly: defaultSchedule('09:00', true),
    },
  );
  const [reportPreview, setReportPreview] = useState<ReportData | null>(null);
  const [reportBusy, setReportBusy] = useState(false);
  const [reportFilterPeriod, setReportFilterPeriod] = useState<'daily' | 'weekly' | 'monthly' | 'custom'>('monthly');
  const [reportFromDate, setReportFromDate] = useState(() => {
    const d = new Date();
    d.setDate(1);
    return d.toISOString().slice(0, 10);
  });
  const [reportToDate, setReportToDate] = useState(() => new Date().toISOString().slice(0, 10));
  const [reportTag, setReportTag] = useState('');
  const [reportPM, setReportPM] = useState('');
  const [reportExcludeCats, setReportExcludeCats] = useState<string[]>([]);
  const [reportFilterUseAI, setReportFilterUseAI] = useState(false);

  useEffect(() => {
    if (settings.reports) setReportCfg(settings.reports);
  }, [settings.reports]);

  useEffect(() => {
    api.listChannels().then(setChannels).catch(() => {});
  }, []);

  const saveReports = async (e: React.FormEvent) => {
    e.preventDefault();
    await api.updateReportSettings(reportCfg);
    onRefreshAll();
    flash(tr('✅ 已儲存日/週/月報排程設定', '✅ Report schedules saved', '✅ レポート設定を保存しました'));
  };

  const handlePreviewReport = async (period: 'daily' | 'weekly' | 'monthly') => {
    setReportBusy(true);
    try {
      setReportPreview(await api.previewReport(period, reportCfg[period].use_ai_summary));
    } catch (err) {
      flash(`${tr('❌ 預覽失敗：', '❌ Preview failed: ', '❌ プレビュー失敗: ')}${err instanceof Error ? err.message : 'unknown'}`);
    } finally {
      setReportBusy(false);
    }
  };

  const handleSendReportNow = async (period: 'daily' | 'weekly' | 'monthly') => {
    const chIds = reportCfg[period].channel_ids || [];
    if (chIds.length === 0) {
      flash(tr('❌ 請先為呢份報告揀選至少一個通知 Channel', '❌ Please select at least one notification target', '❌ 通知ターゲットを1つ以上選択してください'));
      return;
    }
    setReportBusy(true);
    try {
      await api.updateReportSettings(reportCfg);
      const res = await api.sendReportNow(period, chIds, reportCfg[period].use_ai_summary);
      setReportPreview(res);
      flash(tr('✅ 報告已發送到指定 Channel！', '✅ Report sent to selected targets!', '✅ レポートを送信しました！'));
    } catch (err) {
      flash(`${tr('❌ 發送失敗：', '❌ Send failed: ', '❌ 送信失敗: ')}${err instanceof Error ? err.message : 'unknown'}`);
    } finally {
      setReportBusy(false);
    }
  };

  const resetReportTemplate = async () => {
    try {
      const res = await api.getDefaultReportTemplate();
      setReportCfg({ ...reportCfg, template: res.template });
      flash(tr('↩️ 已載入預設報告模板（記得按「儲存所有報告排程設定」）', '↩️ Default report template loaded (click Save to apply)', '↩️ デフォルトテンプレートを読み込みました（保存を押してください）'));
    } catch (err) {
      flash(`${tr('❌ 讀取預設模板失敗：', '❌ Failed to load template: ', '❌ 読込失敗: ')}${(err as Error).message}`);
    }
  };

  return (
    <div className="space-y-4">
      <form onSubmit={saveReports} className="space-y-4">
        {(
          [
            {
              key: 'daily',
              title: tr('📅 日報 (Daily Report)', '📅 Daily Report', '📅 日次レポート'),
              desc: tr('每日定時總結當日支出同對比昨日', 'Daily spending summary compared with yesterday', '当日の支出と前日比を毎日まとめて通知'),
            },
            {
              key: 'weekly',
              title: tr('📆 週報 (Weekly Report)', '📆 Weekly Report', '📆 週次レポート'),
              desc: tr('每週特定日子總結過去 7 日支出趨勢', 'Weekly 7-day spending trend summary', '過去7日間の支出トレンドを毎週通知'),
            },
            {
              key: 'monthly',
              title: tr('📊 月報 (Monthly Report + AI 點評)', '📊 Monthly Report + AI Insights', '📊 月次レポート + AIコメント'),
              desc: tr('每月總結上月/本月消費、預算比例及常用商戶', 'Monthly totals, budget usage, and top merchants', '月間合計・予算消化率・頻出店舗をまとめ通知'),
            },
          ] as const
        ).map(({ key, title, desc }) => {
          const cfg = reportCfg[key];
          const updateCfg = (patch: Partial<ReportScheduleConfig>) =>
            setReportCfg({ ...reportCfg, [key]: { ...cfg, ...patch } });
          return (
            <div key={key} className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <div className="text-sm font-semibold text-white">{title}</div>
                  <div className="text-xs text-slate-400">{desc}</div>
                </div>
                <label className="flex items-center gap-2 text-xs font-medium text-emerald-300">
                  <input
                    type="checkbox"
                    checked={cfg.enabled}
                    onChange={(e) => updateCfg({ enabled: e.target.checked })}
                  />
                  {tr('啟用自動發送', 'Enable schedule', '自動送信を有効化')}
                </label>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
                <div>
                  <label className="block text-xs text-slate-400 mb-1">{tr('發送時間', 'Send Time', '送信時刻')}</label>
                  <input
                    type="time"
                    value={cfg.time || '22:00'}
                    onChange={(e) => updateCfg({ time: e.target.value })}
                    className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                  />
                </div>
                {key === 'weekly' && (
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{tr('星期幾', 'Day of Week', '曜日')}</label>
                    <select
                      value={cfg.day_of_week}
                      onChange={(e) => updateCfg({ day_of_week: Number(e.target.value) })}
                      className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                    >
                      <option value={0}>{tr('星期日', 'Sunday', '日曜日')}</option>
                      <option value={1}>{tr('星期一', 'Monday', '月曜日')}</option>
                      <option value={2}>{tr('星期二', 'Tuesday', '火曜日')}</option>
                      <option value={3}>{tr('星期三', 'Wednesday', '水曜日')}</option>
                      <option value={4}>{tr('星期四', 'Thursday', '木曜日')}</option>
                      <option value={5}>{tr('星期五', 'Friday', '金曜日')}</option>
                      <option value={6}>{tr('星期六', 'Saturday', '土曜日')}</option>
                    </select>
                  </div>
                )}
                {key === 'monthly' && (
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{tr('每月幾號 (1-28)', 'Day of Month (1-28)', '毎月の日付 (1-28)')}</label>
                    <input
                      type="number"
                      min={1}
                      max={28}
                      value={cfg.day_of_month || 1}
                      onChange={(e) => updateCfg({ day_of_month: Number(e.target.value) })}
                      className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                    />
                  </div>
                )}
                <div className="flex items-end pb-2">
                  <label className="flex items-center gap-2 text-xs text-slate-300">
                    <input
                      type="checkbox"
                      checked={cfg.use_ai_summary}
                      onChange={(e) => updateCfg({ use_ai_summary: e.target.checked })}
                    />
                    {tr('加入 AI 消費點評', 'Include AI commentary', 'AIコメントを含める')}
                  </label>
                </div>
              </div>

              <div>
                <div className="text-xs text-slate-400 mb-1.5">
                  {tr(
                    '選擇發送到邊個通知目標（可為日報 / 週報 / 月報分別揀唔同目標，例如 Telegram / Email / Discord / Slack）：',
                    'Select notification targets for this report (each report can use different targets):',
                    'このレポートの送信先ターゲットを選択:',
                  )}
                </div>
                {channels.length === 0 ? (
                  <div className="flex items-center gap-2 text-xs text-amber-300">
                    <span>{tr('尚未設定任何通知目標。', 'No notification targets configured yet.', '通知ターゲットが未設定です。')}</span>
                    <button
                      type="button"
                      onClick={onOpenNotify}
                      className="underline text-emerald-300 hover:text-emerald-200"
                    >
                      {tr('立即去新增通知目標 →', 'Add a target now →', '通知ターゲットを追加 →')}
                    </button>
                  </div>
                ) : (
                  <div className="flex flex-wrap gap-2">
                    {channels.map((ch) => {
                      const selected = (cfg.channel_ids || []).includes(ch.id);
                      return (
                        <label
                          key={ch.id}
                          className={`flex items-center gap-1.5 px-3 py-1.5 rounded-xl border text-xs cursor-pointer transition ${
                            selected
                              ? 'bg-emerald-500/20 border-emerald-500 text-emerald-300'
                              : 'bg-slate-950 border-slate-800 text-slate-400'
                          }`}
                        >
                          <input
                            type="checkbox"
                            checked={selected}
                            onChange={(e) => {
                              const prev = cfg.channel_ids || [];
                              const next = e.target.checked ? [...prev, ch.id] : prev.filter((x) => x !== ch.id);
                              updateCfg({ channel_ids: next });
                            }}
                          />
                          <span>
                            {ch.name} ({ch.type})
                            {!ch.enabled && (
                              <span className="ml-1 text-amber-400">({tr('已停用', 'Disabled', '無効')})</span>
                            )}
                          </span>
                        </label>
                      );
                    })}
                  </div>
                )}
              </div>

              <div className="flex flex-wrap gap-2 pt-1">
                <button
                  type="button"
                  disabled={reportBusy}
                  onClick={() => handlePreviewReport(key)}
                  className="px-3 py-1.5 rounded-xl bg-slate-800 text-slate-200 hover:bg-slate-700 text-xs font-medium"
                >
                  {tr('預覽報告', 'Preview Report', 'プレビュー')}
                </button>
                <button
                  type="button"
                  disabled={reportBusy}
                  onClick={() => handleSendReportNow(key)}
                  className="px-3 py-1.5 rounded-xl bg-sky-500/20 text-sky-300 hover:bg-sky-500/30 text-xs font-medium"
                >
                  {tr('立即發送', 'Send Now', '今すぐ送信')}
                </button>
              </div>
            </div>
          );
        })}

        <details className="group p-4 rounded-2xl bg-slate-900 border border-slate-800">
          <summary className="cursor-pointer list-none flex items-center justify-between gap-2">
            <h3 className="text-sm font-semibold text-white">{tr('進階：自訂報告排版模板 (Report Template)', 'Advanced: Custom Report Template', '詳細：カスタムレポートテンプレート')}</h3>
            <ChevronDown className="w-4 h-4 text-slate-400 transition-transform group-open:rotate-180" />
          </summary>
          <div className="space-y-2.5 mt-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <p className="text-[11px] text-slate-400">
                {tr('可用佔位符：', 'Placeholders: ', 'プレースホルダー: ')}
                <code className="text-emerald-300">{'{{total_amount}}'}</code>,{' '}
                <code className="text-emerald-300">{'{{currency}}'}</code>,{' '}
                <code className="text-emerald-300">{'{{transaction_count}}'}</code>,{' '}
                <code className="text-emerald-300">{'{{budget_line}}'}</code>,{' '}
                <code className="text-emerald-300">{'{{pace_line}}'}</code>,{' '}
                <code className="text-emerald-300">{'{{income_line}}'}</code>,{' '}
                <code className="text-emerald-300">{'{{refund_line}}'}</code>,{' '}
                <code className="text-emerald-300">{'{{delta_line}}'}</code>,{' '}
                <code className="text-emerald-300">{'{{top_categories_block}}'}</code>,{' '}
                <code className="text-emerald-300">{'{{top_transactions_block}}'}</code>,{' '}
                <code className="text-emerald-300">{'{{payment_methods_block}}'}</code>,{' '}
                <code className="text-emerald-300">{'{{top_tags_block}}'}</code>,{' '}
                <code className="text-emerald-300">{'{{top_merchants_block}}'}</code>,{' '}
                <code className="text-emerald-300">{'{{ai_summary_block}}'}</code>
              </p>
              <button
                type="button"
                onClick={resetReportTemplate}
                className="flex items-center gap-1.5 px-3 py-1.5 rounded-xl bg-slate-800 text-slate-200 text-xs hover:bg-slate-700"
              >
                <RotateCcw className="w-3.5 h-3.5" /> {tr('重設預設模板', 'Reset Default Template', 'デフォルトに戻す')}
              </button>
            </div>
            <textarea
              rows={7}
              placeholder={tr('留空即使用系統預設報告排版...', 'Leave blank to use default report template...', '空欄時はデフォルトテンプレートを使用...')}
              value={reportCfg.template || ''}
              onChange={(e) => setReportCfg({ ...reportCfg, template: e.target.value })}
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs font-mono text-slate-100"
            />
          </div>
        </details>

        <button
          type="submit"
          className="px-5 py-2.5 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-sm hover:bg-emerald-400"
        >
          {tr('儲存所有報告排程設定', 'Save Report Schedules', 'レポート設定を保存')}
        </button>
      </form>

      <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
        <h3 className="text-sm font-semibold text-white">
          {tr('即時篩選 / 自訂區間報告產生器', 'Custom & Filtered Report Generator', 'カスタム・条件指定レポート生成')}
        </h3>
        <div className="grid grid-cols-1 sm:grid-cols-4 gap-2.5">
          <div>
            <label className="block text-[11px] text-slate-400 mb-1">{tr('期間', 'Period', '期間')}</label>
            <select
              value={reportFilterPeriod}
              onChange={(e) => setReportFilterPeriod(e.target.value as 'daily' | 'weekly' | 'monthly' | 'custom')}
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
            >
              <option value="daily">{tr('日報 (今日)', 'Daily (Today)', '日報 (今日)')}</option>
              <option value="weekly">{tr('週報 (近 7 日)', 'Weekly (7 days)', '週報 (7日間)')}</option>
              <option value="monthly">{tr('月報 (本週期)', 'Monthly (Cycle)', '月報 (今期)')}</option>
              <option value="custom">{tr('自訂日期區間', 'Custom Date Range', 'カスタム期間')}</option>
            </select>
          </div>
          <div>
            <label className="block text-[11px] text-slate-400 mb-1">{tr('篩選標籤 (Tag)', 'Filter by Tag', 'タグ絞込')}</label>
            <input
              type="text"
              placeholder="e.g. travel"
              value={reportTag}
              onChange={(e) => setReportTag(e.target.value)}
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
            />
          </div>
          <div>
            <label className="block text-[11px] text-slate-400 mb-1">{tr('篩選付款方式', 'Payment Method', '支払方法')}</label>
            <select
              value={reportPM}
              onChange={(e) => setReportPM(e.target.value)}
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
            >
              <option value="">{tr('全部付款方式', 'All Payment Methods', 'すべての支払方法')}</option>
              {(settings.general.payment_methods || []).map((pm) => (
                <option key={pm} value={pm}>
                  {pm}
                </option>
              ))}
            </select>
          </div>
          <div className="flex items-end">
            <label className="flex items-center gap-2 text-xs text-slate-300 pb-2">
              <input
                type="checkbox"
                checked={reportFilterUseAI}
                onChange={(e) => setReportFilterUseAI(e.target.checked)}
              />
              {tr('附 AI 點評', 'Include AI Summary', 'AIコメント付')}
            </label>
          </div>
        </div>

        {reportFilterPeriod === 'custom' && (
          <div className="grid grid-cols-2 gap-2.5">
            <div>
              <label className="block text-[11px] text-slate-400 mb-1">{tr('開始日期', 'From Date', '開始日')}</label>
              <input
                type="date"
                value={reportFromDate}
                onChange={(e) => setReportFromDate(e.target.value)}
                className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
              />
            </div>
            <div>
              <label className="block text-[11px] text-slate-400 mb-1">{tr('結束日期', 'To Date', '終了日')}</label>
              <input
                type="date"
                value={reportToDate}
                onChange={(e) => setReportToDate(e.target.value)}
                className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
              />
            </div>
          </div>
        )}

        {categories.length > 0 && (
          <div>
            <div className="text-[11px] text-slate-400 mb-1.5">
              {tr('排除分類（點擊切換，例如排除固定租金）：', 'Exclude Categories (click to toggle):', '除外カテゴリ（クリックで切替）:')}
            </div>
            <div className="flex flex-wrap gap-1.5">
              {categories.map((c) => {
                const excluded = reportExcludeCats.includes(c.id);
                return (
                  <button
                    key={c.id}
                    type="button"
                    onClick={() =>
                      setReportExcludeCats((prev) =>
                        excluded ? prev.filter((id) => id !== c.id) : [...prev, c.id],
                      )
                    }
                    className={`px-2.5 py-1 rounded-full text-xs border transition ${
                      excluded
                        ? 'bg-red-500/15 border-red-500/40 text-red-300 line-through'
                        : 'bg-slate-950 border-slate-800 text-slate-300 hover:border-slate-700'
                    }`}
                  >
                    {c.icon} {c.name}
                  </button>
                );
              })}
            </div>
          </div>
        )}

        <div className="flex flex-wrap gap-2 pt-1">
          <button
            type="button"
            disabled={reportBusy}
            onClick={async () => {
              setReportBusy(true);
              try {
                const filters = {
                  from_date: reportFilterPeriod === 'custom' ? reportFromDate : undefined,
                  to_date: reportFilterPeriod === 'custom' ? reportToDate : undefined,
                  tag: reportTag.trim() || undefined,
                  payment_method: reportPM || undefined,
                  exclude_categories: reportExcludeCats.length > 0 ? reportExcludeCats : undefined,
                };
                setReportPreview(await api.previewReport(reportFilterPeriod, reportFilterUseAI, filters));
              } catch (err) {
                flash(`${tr('❌ 生成失敗：', '❌ Preview failed: ', '❌ 生成失敗: ')}${(err as Error).message}`);
              } finally {
                setReportBusy(false);
              }
            }}
            className="px-3.5 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400 disabled:opacity-50"
          >
            {tr('生成預覽報告', 'Generate Preview', 'プレビュー生成')}
          </button>
          <button
            type="button"
            disabled={reportBusy}
            onClick={async () => {
              setReportBusy(true);
              try {
                const filters = {
                  from_date: reportFilterPeriod === 'custom' ? reportFromDate : undefined,
                  to_date: reportFilterPeriod === 'custom' ? reportToDate : undefined,
                  tag: reportTag.trim() || undefined,
                  payment_method: reportPM || undefined,
                  exclude_categories: reportExcludeCats.length > 0 ? reportExcludeCats : undefined,
                };
                const defaultCh = reportCfg.monthly.channel_ids?.length
                  ? reportCfg.monthly.channel_ids
                  : channels.filter((c) => c.enabled).map((c) => c.id);
                const data = await api.sendReportNow(reportFilterPeriod, defaultCh, reportFilterUseAI, filters);
                setReportPreview(data);
                flash(tr('✅ 自訂報告已發送！', '✅ Custom report sent!', '✅ カスタムレポートを送信しました！'));
              } catch (err) {
                flash(`${tr('❌ 發送失敗：', '❌ Send failed: ', '❌ 送信失敗: ')}${(err as Error).message}`);
              } finally {
                setReportBusy(false);
              }
            }}
            className="px-3.5 py-2 rounded-xl bg-sky-500/20 text-sky-300 border border-sky-500/30 hover:bg-sky-500/30 text-xs font-medium disabled:opacity-50"
          >
            {tr('發送到通知目標', 'Send to Targets', 'ターゲットへ送信')}
          </button>
        </div>
      </div>

      {reportPreview && (
        <ReportCard
          report={reportPreview}
          onCopied={() => flash(tr('✅ 已複製報告內容', '✅ Report copied', '✅ レポートをコピーしました'))}
        />
      )}
    </div>
  );
};
