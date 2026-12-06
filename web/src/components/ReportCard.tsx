import React, { useState } from 'react';
import { Copy, Printer } from 'lucide-react';
import { useI18n } from '../i18n';
import type { ReportData } from '../types';
import { formatMoney } from '../pages/DashboardPage';
import { copyText } from '../utils/clipboard';

interface ReportCardProps {
  report: ReportData;
  onCopied?: () => void;
}

const DONUT_COLORS = ['#10b981', '#0ea5e9', '#f59e0b', '#ec4899', '#8b5cf6', '#64748b'];

export const ReportCard: React.FC<ReportCardProps> = ({ report, onCopied }) => {
  const { tr } = useI18n();
  const [viewMode, setViewMode] = useState<'visual' | 'text'>('visual');

  const topCats = report.top_categories || [];
  const totalForChart = topCats.reduce((s, c) => s + Math.max(0, c.total_amount), 0) || 1;
  const radius = 42;
  const circumference = 2 * Math.PI * radius;
  let cumulative = 0;

  return (
    <div className="p-4 sm:p-5 rounded-2xl bg-slate-900 border border-emerald-500/30 space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <div className="text-sm sm:text-base font-bold text-emerald-300">{report.title}</div>
          <div className="text-[11px] text-slate-400">{report.label}</div>
        </div>
        <div className="flex items-center gap-1.5 print:hidden">
          <div className="flex rounded-xl bg-slate-950 border border-slate-800 p-0.5 text-[11px]">
            <button
              type="button"
              onClick={() => setViewMode('visual')}
              className={`px-2.5 py-1 rounded-lg font-medium transition ${
                viewMode === 'visual' ? 'bg-emerald-500 text-slate-950' : 'text-slate-400 hover:text-white'
              }`}
            >
              {tr('🎨 視覺化', '🎨 Visual', '🎨 ビジュアル')}
            </button>
            <button
              type="button"
              onClick={() => setViewMode('text')}
              className={`px-2.5 py-1 rounded-lg font-medium transition ${
                viewMode === 'text' ? 'bg-emerald-500 text-slate-950' : 'text-slate-400 hover:text-white'
              }`}
            >
              {tr('📝 純文字', '📝 Plain Text', '📝 テキスト')}
            </button>
          </div>
          <button
            type="button"
            onClick={async () => {
              await copyText(`${report.title}\n\n${report.message}`);
              onCopied?.();
            }}
            className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-xl bg-slate-800 hover:bg-slate-700 text-xs text-slate-200 border border-slate-700"
          >
            <Copy className="w-3.5 h-3.5" /> {tr('複製', 'Copy', 'コピー')}
          </button>
          <button
            type="button"
            onClick={() => window.print()}
            className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-xl bg-slate-800 hover:bg-slate-700 text-xs text-slate-200 border border-slate-700"
          >
            <Printer className="w-3.5 h-3.5" /> PDF
          </button>
        </div>
      </div>

      {viewMode === 'text' ? (
        <pre className="text-xs text-slate-200 whitespace-pre-wrap font-sans leading-relaxed p-3 rounded-xl bg-slate-950 border border-slate-800">
          {report.message}
        </pre>
      ) : (
        <div className="space-y-4">
          {/* KPI Strip */}
          <div className="grid grid-cols-2 sm:grid-cols-4 gap-2.5">
            <div className="p-3 rounded-xl bg-slate-950 border border-slate-800">
              <div className="text-[11px] text-slate-400">{tr('總支出', 'Net Spend', '純支出')}</div>
              <div className="text-lg font-bold text-white tabular-nums mt-0.5">
                {formatMoney(report.total_amount, report.currency)}
              </div>
              <div className="text-[11px] text-slate-500">
                {tr(`${report.transaction_count} 筆`, `${report.transaction_count} tx`, `${report.transaction_count} 件`)}
              </div>
            </div>
            <div className="p-3 rounded-xl bg-slate-950 border border-slate-800">
              <div className="text-[11px] text-slate-400">{tr('對比上期', 'vs Previous', '前期比')}</div>
              <div
                className={`text-lg font-bold tabular-nums mt-0.5 ${
                  report.prev_total_amount > 0
                    ? report.delta_percent > 0
                      ? 'text-red-300'
                      : 'text-emerald-300'
                    : 'text-slate-400'
                }`}
              >
                {report.prev_total_amount > 0
                  ? `${report.delta_percent >= 0 ? '+' : ''}${report.delta_percent.toFixed(1)}%`
                  : '—'}
              </div>
              <div className="text-[11px] text-slate-500 tabular-nums">
                {report.prev_total_amount > 0 ? formatMoney(report.prev_total_amount, report.currency) : tr('無上期資料', 'No prior data', 'データなし')}
              </div>
            </div>
            <div className="p-3 rounded-xl bg-slate-950 border border-slate-800">
              <div className="text-[11px] text-slate-400">{tr('日均支出', 'Daily Avg', '日平均')}</div>
              <div className="text-lg font-bold text-white tabular-nums mt-0.5">
                {formatMoney(report.daily_average || 0, report.currency)}
              </div>
              {report.projected_spend && report.projected_spend > 0 ? (
                <div className="text-[11px] text-amber-300 tabular-nums">
                  {tr('預計全期', 'Projected', '予測')} {formatMoney(report.projected_spend, report.currency)}
                </div>
              ) : (
                <div className="text-[11px] text-slate-500">{report.currency}</div>
              )}
            </div>
            <div className="p-3 rounded-xl bg-slate-950 border border-slate-800">
              <div className="text-[11px] text-slate-400">{tr('收入 / 預算', 'Income / Budget', '収入 / 予算')}</div>
              <div className="text-lg font-bold text-emerald-300 tabular-nums mt-0.5">
                {report.total_income && report.total_income > 0
                  ? formatMoney(report.total_income, report.currency)
                  : report.monthly_budget && report.monthly_budget > 0
                    ? `${Math.round((report.total_amount / report.monthly_budget) * 100)}%`
                    : '—'}
              </div>
              <div className="text-[11px] text-slate-500 tabular-nums">
                {report.monthly_budget && report.monthly_budget > 0
                  ? `${tr('預算', 'Budget', '予算')} ${formatMoney(report.monthly_budget, report.currency)}`
                  : tr('未設預算', 'No budget', '予算未設定')}
              </div>
            </div>
          </div>

          {/* SVG Donut Chart + Category Breakdown */}
          {topCats.length > 0 && (
            <div className="grid grid-cols-1 sm:grid-cols-5 gap-4 p-3.5 rounded-xl bg-slate-950 border border-slate-800 items-center">
              <div className="sm:col-span-2 flex justify-center">
                <svg viewBox="0 0 120 120" className="w-32 h-32 -rotate-90">
                  <circle cx="60" cy="60" r={radius} fill="none" stroke="#1e293b" strokeWidth="14" />
                  {topCats.slice(0, 6).map((c, idx) => {
                    const frac = Math.max(0, c.total_amount) / totalForChart;
                    const dash = frac * circumference;
                    const offset = -cumulative * circumference;
                    cumulative += frac;
                    return (
                      <circle
                        key={c.category_id}
                        cx="60"
                        cy="60"
                        r={radius}
                        fill="none"
                        stroke={c.category_color || DONUT_COLORS[idx % DONUT_COLORS.length]}
                        strokeWidth="14"
                        strokeDasharray={`${dash} ${circumference - dash}`}
                        strokeDashoffset={offset}
                      />
                    );
                  })}
                </svg>
              </div>
              <div className="sm:col-span-3 space-y-2">
                {topCats.slice(0, 6).map((c, idx) => {
                  const pct = Math.round((Math.max(0, c.total_amount) / totalForChart) * 100);
                  return (
                    <div key={c.category_id} className="flex items-center justify-between text-xs gap-2">
                      <div className="flex items-center gap-2 min-w-0">
                        <span
                          className="w-2.5 h-2.5 rounded-full shrink-0"
                          style={{ backgroundColor: c.category_color || DONUT_COLORS[idx % DONUT_COLORS.length] }}
                        />
                        <span className="truncate text-slate-200">
                          {c.category_icon} {c.category_name}
                        </span>
                      </div>
                      <span className="tabular-nums text-slate-300 shrink-0">
                        {formatMoney(c.total_amount, report.currency)} ({pct}%)
                      </span>
                    </div>
                  );
                })}
              </div>
            </div>
          )}

          {/* Top Transactions & Payment Methods */}
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            {report.top_transactions && report.top_transactions.length > 0 && (
              <div className="p-3 rounded-xl bg-slate-950 border border-slate-800 space-y-1.5">
                <div className="text-xs font-semibold text-white">🏆 {tr('最大單筆 Top 3', 'Top 3 Expenses', '高額支出 Top 3')}</div>
                {report.top_transactions.map((tx) => (
                  <div key={tx.id} className="flex items-center justify-between text-xs text-slate-300">
                    <span className="truncate">{tx.merchant}</span>
                    <span className="font-semibold text-white tabular-nums shrink-0 ml-2">
                      {formatMoney(tx.amount, tx.currency)}
                    </span>
                  </div>
                ))}
              </div>
            )}
            {report.payment_methods && report.payment_methods.length > 0 && (
              <div className="p-3 rounded-xl bg-slate-950 border border-slate-800 space-y-1.5">
                <div className="text-xs font-semibold text-white">💳 {tr('付款方式分佈', 'Payment Methods', '支払方法内訳')}</div>
                {report.payment_methods.slice(0, 4).map((pm) => (
                  <div key={pm.payment_method} className="flex items-center justify-between text-xs text-slate-300">
                    <span className="truncate">{pm.payment_method}</span>
                    <span className="tabular-nums text-slate-200 shrink-0 ml-2">
                      {formatMoney(pm.total_amount, report.currency)} ({pm.count})
                    </span>
                  </div>
                ))}
              </div>
            )}
          </div>

          {report.ai_summary && (
            <div className="p-3 rounded-xl bg-emerald-500/10 border border-emerald-500/30 text-xs text-emerald-200 whitespace-pre-wrap leading-relaxed">
              <div className="font-semibold text-emerald-300 mb-1">🤖 {tr('AI 消費點評', 'AI Commentary', 'AI コメント')}</div>
              {report.ai_summary}
            </div>
          )}
        </div>
      )}
    </div>
  );
};
