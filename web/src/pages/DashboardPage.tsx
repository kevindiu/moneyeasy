import React, { useEffect, useState } from 'react';
import { AlertTriangle, ArrowRight, ChevronLeft, ChevronRight, Inbox, Sparkles, TrendingUp, X } from 'lucide-react';
import { api } from '../api/client';
import { useI18n } from '../i18n';
import type { DashboardPeriod, DashboardSummary, RawEventStatus, Transaction, TxType } from '../types';

interface DashboardPageProps {
  refreshKey: number;
  onNavigate: (
    tab: 'dashboard' | 'transactions' | 'inbox' | 'csv' | 'settings',
    opts?: {
      inboxStatus?: '' | RawEventStatus;
      txCategoryId?: string;
      txMonth?: string;
      settingsTab?: string;
    },
  ) => void;
  onOpenQuickAdd: () => void;
  onEditTx: (tx: Transaction) => void;
}

function formatLocalYMD(d: Date): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

function shiftAnchor(anchor: string, period: DashboardPeriod, delta: number): string {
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

export const DashboardPage: React.FC<DashboardPageProps> = ({
  refreshKey,
  onNavigate,
  onOpenQuickAdd,
  onEditTx,
}) => {
  const { t, tr } = useI18n();
  const [period, setPeriod] = useState<DashboardPeriod>('month');
  const [anchorDate, setAnchorDate] = useState(() => formatLocalYMD(new Date()));
  const [summary, setSummary] = useState<DashboardSummary | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [selectedBarIdx, setSelectedBarIdx] = useState<number | null>(null);
  const [onboardingDismissed, setOnboardingDismissed] = useState(
    () => localStorage.getItem('moneyeasy_onboarding_dismissed') === '1',
  );

  useEffect(() => {
    let active = true;
    setLoading(true);
    setSelectedBarIdx(null);
    api
      .getDashboard(period, anchorDate)
      .then((res) => {
        if (active) {
          setSummary(res);
          setError('');
        }
      })
      .catch((err) => {
        if (active) setError(err instanceof Error ? err.message : tr('載入失敗', 'Failed to load', '読み込みに失敗しました'));
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [period, anchorDate, refreshKey]);

  const maxDaily = Math.max(1, ...(summary?.daily_trend.map((d) => Math.max(0, d.total_amount)) || [1]));
  const todayYMD = formatLocalYMD(new Date());
  const displayLabel = summary?.label || (period === 'month' ? anchorDate.slice(0, 7) : period === 'year' ? anchorDate.slice(0, 4) : anchorDate);

  return (
    <div className="space-y-5">
      {/* Period Switcher + Date Navigator */}
      <div className="flex flex-wrap items-center justify-between gap-2.5">
        <h1 className="text-xl font-bold text-white">{t('dashboard.title')}</h1>
        <div className="flex flex-wrap items-center gap-2">
          <div className="flex items-center gap-0.5 bg-slate-900 border border-slate-800 rounded-xl p-1">
            {(['day', 'week', 'month', 'year'] as DashboardPeriod[]).map((p) => (
              <button
                key={p}
                type="button"
                onClick={() => setPeriod(p)}
                className={`px-2.5 py-1 rounded-lg text-xs font-medium transition ${
                  period === p
                    ? 'bg-emerald-500 text-slate-950 font-semibold'
                    : 'text-slate-400 hover:text-white'
                }`}
              >
                {t(`dashboard.period.${p}`)}
              </button>
            ))}
          </div>
          <div className="flex items-center gap-1 bg-slate-900 border border-slate-800 rounded-xl p-1">
            <button
              type="button"
              onClick={() => setAnchorDate((a) => shiftAnchor(a, period, -1))}
              className="p-1.5 rounded-lg text-slate-400 hover:text-white hover:bg-slate-800"
            >
              <ChevronLeft className="w-4 h-4" />
            </button>
            <span className="px-2 text-xs sm:text-sm font-medium text-slate-200 tabular-nums whitespace-nowrap">
              {displayLabel}
            </span>
            <button
              type="button"
              onClick={() => setAnchorDate((a) => shiftAnchor(a, period, 1))}
              className="p-1.5 rounded-lg text-slate-400 hover:text-white hover:bg-slate-800"
            >
              <ChevronRight className="w-4 h-4" />
            </button>
          </div>
          {anchorDate !== todayYMD && (
            <button
              type="button"
              onClick={() => setAnchorDate(todayYMD)}
              className="px-2.5 py-1.5 rounded-xl bg-slate-900 border border-slate-800 text-xs text-emerald-300 hover:border-emerald-500/40"
            >
              {t('dashboard.today')}
            </button>
          )}
        </div>
      </div>

      {error && (
        <div className="p-3 rounded-xl bg-red-500/15 border border-red-500/30 text-red-300 text-sm">
          {error}
        </div>
      )}

      {/* Quick Start Onboarding Card (shown when empty and not dismissed) */}
      {!loading && summary && summary.transaction_count === 0 && !onboardingDismissed && (
        <div className="p-4 rounded-2xl bg-slate-900 border border-emerald-500/30 space-y-3">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2 text-sm font-semibold text-emerald-300">
              <Sparkles className="w-4 h-4" />
              {tr('歡迎使用 MoneyEasy！3 步快速開始', 'Welcome to MoneyEasy! Quick Start', 'MoneyEasy へようこそ！3ステップ設定')}
            </div>
            <button
              type="button"
              aria-label="Dismiss quick start"
              onClick={() => {
                localStorage.setItem('moneyeasy_onboarding_dismissed', '1');
                setOnboardingDismissed(true);
              }}
              className="p-1 rounded-lg text-slate-500 hover:text-slate-300"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
            <button
              type="button"
              onClick={() => onNavigate('settings', { settingsTab: 'general' })}
              className="p-3 rounded-xl bg-slate-950/70 border border-slate-800 hover:border-emerald-500/40 text-left transition"
            >
              <div className="text-xs font-semibold text-white">1. {tr('揀地區與貨幣', 'Region & Currency', '地域・通貨設定')}</div>
              <div className="text-[11px] text-slate-400 mt-0.5">
                {tr('一鍵套用預設貨幣、時區同付款方式', 'Apply currency, timezone & payment methods', '通貨・タイムゾーンを一括設定')}
              </div>
            </button>
            <button
              type="button"
              onClick={() => onNavigate('settings', { settingsTab: 'llm' })}
              className="p-3 rounded-xl bg-slate-950/70 border border-slate-800 hover:border-emerald-500/40 text-left transition"
            >
              <div className="text-xs font-semibold text-white">2. {tr('設定 AI / 自動入帳', 'Connect AI & Ingest', 'AI・自動記帳連携')}</div>
              <div className="text-[11px] text-slate-400 mt-0.5">
                {tr('填入 Gemini / OpenAI Key 啟用自動解析', 'Add LLM key for Push / Email parsing', 'APIキーを設定して自動解析を有効化')}
              </div>
            </button>
            <button
              type="button"
              onClick={onOpenQuickAdd}
              className="p-3 rounded-xl bg-emerald-500/10 border border-emerald-500/30 hover:bg-emerald-500/20 text-left transition"
            >
              <div className="text-xs font-semibold text-emerald-300">3. {tr('記第一筆數', 'Add First Entry', '最初の取引を記録')}</div>
              <div className="text-[11px] text-emerald-200/70 mt-0.5">
                {tr('試下用「一句話快速填表」即時入數', 'Try natural-language quick entry now', '自然言語クイック入力を試す')}
              </div>
            </button>
          </div>
        </div>
      )}

      {/* Alerts for Needs Review / Skipped */}
      {summary && summary.needs_review_count > 0 && (
        <button
          onClick={() => onNavigate('inbox', { inboxStatus: 'needs_review' })}
          className="w-full flex items-center justify-between p-3.5 rounded-2xl bg-amber-500/15 border border-amber-500/30 text-amber-200 hover:bg-amber-500/20 transition text-left"
        >
          <div className="flex items-center gap-3">
            <AlertTriangle className="w-5 h-5 text-amber-400 shrink-0" />
            <div>
              <div className="text-sm font-semibold">
                {tr(
                  `有 ${summary.needs_review_count} 條事件待確認`,
                  `${summary.needs_review_count} events need review`,
                  `${summary.needs_review_count} 件の未確認イベントがあります`,
                )}
              </div>
              <div className="text-xs text-amber-300/80">
                {tr(
                  '撳呢度去事件匣檢視或一鍵補記',
                  'Tap here to review or rescue in Event Inbox',
                  'タップして受信ボックスで確認・記帳できます',
                )}
              </div>
            </div>
          </div>
          <ArrowRight className="w-4 h-4 text-amber-300" />
        </button>
      )}

      {/* KPI Cards */}
      <div className="grid grid-cols-2 sm:grid-cols-3 gap-3">
        <div className="col-span-2 sm:col-span-1 p-4 rounded-2xl bg-gradient-to-br from-emerald-950/80 to-slate-900 border border-emerald-500/20">
          <div className="text-xs text-emerald-300/80 font-medium">{t(`dashboard.spend.${period}`)}</div>
          <div className="mt-1 text-2xl sm:text-3xl font-bold text-white tabular-nums">
            {loading ? '...' : formatMoney(summary?.total_amount || 0, summary?.currency || 'USD')}
          </div>
          <div className="mt-1 text-xs text-slate-400">
            {tr(`${summary?.transaction_count || 0} 筆交易`, `${summary?.transaction_count || 0} transactions`, `${summary?.transaction_count || 0} 件`)}
            {(summary?.total_refund || 0) > 0 && (
              <span className="text-sky-300">
                {' '}
                · {t('tx.type.refund')} {formatMoney(summary?.total_refund || 0, summary?.currency || 'USD')}
              </span>
            )}
          </div>
          {(summary?.total_income || 0) > 0 && (
            <div className="mt-1 text-xs text-emerald-300">
              {t('tx.type.income')} {formatMoney(summary?.total_income || 0, summary?.currency || 'USD')} · {tr('結餘', 'Net', '純収支')}{' '}
              {formatMoney(summary?.net_amount || 0, summary?.currency || 'USD')}
            </div>
          )}
          {period === 'month' && (summary?.monthly_budget || 0) > 0 && (() => {
            const budget = summary!.monthly_budget!;
            const pct = Math.max(0, ((summary?.total_amount || 0) / budget) * 100);
            const warnAt = summary?.budget_alert_threshold || 80;
            const barColor = pct >= 100 ? 'bg-red-500' : pct >= warnAt ? 'bg-amber-400' : 'bg-emerald-400';
            const textColor = pct >= 100 ? 'text-red-300' : pct >= warnAt ? 'text-amber-300' : 'text-emerald-300';
            return (
              <div className="mt-2.5 pt-2 border-t border-emerald-500/20">
                <div className="flex items-center justify-between text-[11px] mb-1">
                  <span className="text-slate-400">
                    {tr('全月預算', 'Monthly Budget', '月間予算')} {formatMoney(budget, summary?.currency || 'USD')}
                  </span>
                  <span className={`font-semibold tabular-nums ${textColor}`}>{pct.toFixed(0)}%</span>
                </div>
                <div className="h-1.5 rounded-full bg-slate-800 overflow-hidden">
                  <div
                    className={`h-full rounded-full transition-all ${barColor}`}
                    style={{ width: `${Math.min(100, pct)}%` }}
                  />
                </div>
              </div>
            );
          })()}
        </div>

        <button
          onClick={() => onNavigate('inbox')}
          className="p-4 rounded-2xl bg-slate-900 border border-slate-800 hover:border-slate-700 text-left transition"
        >
          <div className="flex items-center gap-1.5 text-xs text-slate-400">
            <Inbox className="w-3.5 h-3.5" /> {tr('已略過 / 待處理', 'Skipped / Pending', 'スキップ / 未確認')}
          </div>
          <div className="mt-1 text-2xl font-bold text-white tabular-nums">
            {(summary?.skipped_count || 0) + (summary?.needs_review_count || 0)}
          </div>
          <div className="mt-1 text-xs text-slate-400">
            {tr(
              `Skip ${summary?.skipped_count || 0} · 待審 ${summary?.needs_review_count || 0}`,
              `Skipped ${summary?.skipped_count || 0} · Review ${summary?.needs_review_count || 0}`,
              `スキップ ${summary?.skipped_count || 0} · 未確認 ${summary?.needs_review_count || 0}`,
            )}
          </div>
        </button>

        <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 flex flex-col justify-between">
          <div className="flex items-center gap-1.5 text-xs text-slate-400">
            <TrendingUp className="w-3.5 h-3.5 text-emerald-400" /> {t('dashboard.incomeBalance')}
          </div>
          <div
            className={`mt-1 text-2xl font-bold tabular-nums ${
              (summary?.net_amount || 0) >= 0 ? 'text-emerald-400' : 'text-slate-100'
            }`}
          >
            {loading
              ? '...'
              : `${(summary?.net_amount || 0) > 0 ? '+' : ''}${formatMoney(
                  summary?.net_amount || 0,
                  summary?.currency || 'USD',
                )}`}
          </div>
          <div className="mt-1 text-xs text-slate-400 tabular-nums">
            {t('tx.type.income')} {formatMoney(summary?.total_income || 0, summary?.currency || 'USD')}
            {(summary?.total_refund || 0) > 0 && (
              <span className="text-sky-300">
                {' '}
                · {t('tx.type.refund')} {formatMoney(summary?.total_refund || 0, summary?.currency || 'USD')}
              </span>
            )}
          </div>
        </div>
      </div>

      {/* Daily Trend Bar Chart */}
      {summary && summary.daily_trend.length > 0 && (() => {
        const activeBar = selectedBarIdx !== null ? summary.daily_trend[selectedBarIdx] : null;
        return (
          <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800">
            <div className="flex items-center justify-between gap-2 mb-3">
              <h2 className="text-sm font-semibold text-white">{t(`dashboard.trend.${period}`)}</h2>
              {activeBar ? (
                <span className="px-2 py-0.5 rounded-lg bg-emerald-500/15 border border-emerald-500/30 text-xs text-emerald-300 tabular-nums">
                  {activeBar.date}: {formatMoney(activeBar.total_amount, summary.currency)} ({tr(`${activeBar.count}筆`, `${activeBar.count} tx`, `${activeBar.count}件`)})
                </span>
              ) : (
                <span className="text-xs text-slate-500">{displayLabel}</span>
              )}
            </div>
            <div className="flex items-end gap-1 h-24">
              {summary.daily_trend.map((d, idx) => {
                const barAmt = Math.max(0, d.total_amount);
                const pct = Math.max(4, Math.round((barAmt / maxDaily) * 100));
                const isSelected = selectedBarIdx === idx;
                const tickLabel =
                  period === 'day'
                    ? idx % 4 === 0
                      ? d.date.slice(0, 2)
                      : ''
                    : period === 'week'
                      ? d.date.slice(5)
                      : period === 'year'
                        ? String(Number(d.date.slice(-2)))
                        : Number(d.date.slice(-2)) % 5 === 0
                          ? String(Number(d.date.slice(-2)))
                          : '';
                return (
                  <button
                    key={d.date}
                    type="button"
                    onClick={() => setSelectedBarIdx(isSelected ? null : idx)}
                    onMouseEnter={() => setSelectedBarIdx(idx)}
                    title={`${d.date}: ${formatMoney(d.total_amount, summary.currency)} (${tr(`${d.count}筆`, `${d.count} tx`, `${d.count}件`)})`}
                    className="flex-1 flex flex-col items-center justify-end h-full group focus:outline-none"
                  >
                    <div
                      className={`w-full rounded-t-sm transition-all ${
                        isSelected
                          ? 'bg-emerald-300 ring-1 ring-emerald-200/70'
                          : barAmt > 0
                            ? 'bg-emerald-500/80 group-hover:bg-emerald-400'
                            : 'bg-slate-800/70'
                      }`}
                      style={{ height: barAmt > 0 ? `${pct}%` : '3px' }}
                    />
                    {tickLabel && (
                      <span className="text-[9px] text-slate-500 mt-1">{tickLabel}</span>
                    )}
                  </button>
                );
              })}
            </div>
          </div>
        );
      })()}

      {/* Category Breakdown */}
      <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800">
        <div className="flex items-center justify-between mb-3">
          <h2 className="text-sm font-semibold text-white">{t('dashboard.categoryBreakdown')}</h2>
          {summary && summary.category_breakdown.length > 0 && (
            <span className="text-[11px] text-slate-500">
              {tr('點擊分類查看細項', 'Tap category to filter', 'タップで明細を表示')}
            </span>
          )}
        </div>
        {!summary || summary.category_breakdown.length === 0 ? (
          <p className="text-sm text-slate-500 py-4 text-center">{t('dashboard.noCategoryData')}</p>
        ) : (
          <div className="space-y-2">
            {summary.category_breakdown.map((c) => {
              const pct =
                summary.total_amount > 0
                  ? Math.round((c.total_amount / summary.total_amount) * 100)
                  : 0;
              return (
                <button
                  key={c.category_id}
                  type="button"
                  onClick={() =>
                    onNavigate('transactions', {
                      txCategoryId: c.category_id,
                      txMonth: period === 'month' && (summary.billing_cycle_start_day || 1) === 1 ? summary.month : '',
                    })
                  }
                  className="w-full text-left p-2 -mx-2 rounded-xl hover:bg-slate-800/50 transition space-y-1"
                >
                  <div className="flex items-center justify-between text-sm">
                    <div className="flex items-center gap-2">
                      <span>{c.category_icon}</span>
                      <span className="font-medium text-slate-200">{c.category_name}</span>
                      <span className="text-xs text-slate-500">({c.count})</span>
                      {period === 'month' && c.budget_monthly > 0 && (
                        <span
                          className={`text-[11px] px-1.5 py-0.5 rounded ${
                            c.total_amount > c.budget_monthly
                              ? 'bg-red-500/20 text-red-300'
                              : c.total_amount >= c.budget_monthly * 0.8
                                ? 'bg-amber-500/20 text-amber-300'
                                : 'bg-slate-800 text-slate-400'
                          }`}
                        >
                          {tr('預算', 'Budget', '予算')} {Math.round((c.total_amount / c.budget_monthly) * 100)}% (
                          {formatMoney(c.budget_monthly, summary.currency)})
                        </span>
                      )}
                    </div>
                    <div className="flex items-center gap-2 tabular-nums">
                      <span className="font-semibold text-white">
                        {formatMoney(c.total_amount, summary.currency)}
                      </span>
                      <span className="text-xs text-slate-400 w-9 text-right">{pct}%</span>
                    </div>
                  </div>
                  <div className="h-2 rounded-full bg-slate-800 overflow-hidden">
                    <div
                      className="h-full rounded-full"
                      style={{
                        width: `${Math.max(3, pct)}%`,
                        backgroundColor: c.category_color || '#10b981',
                      }}
                    />
                  </div>
                </button>
              );
            })}
          </div>
        )}
      </div>

      {/* Recent Transactions */}
      <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800">
        <div className="flex items-center justify-between mb-3">
          <h2 className="text-sm font-semibold text-white">{t('dashboard.recentTx')}</h2>
          <button
            onClick={() => onNavigate('transactions')}
            className="text-xs text-emerald-400 hover:text-emerald-300"
          >
            {t('dashboard.seeAll')}
          </button>
        </div>
        {!summary || summary.recent_transactions.length === 0 ? (
          <p className="text-sm text-slate-500 py-4 text-center">{t('dashboard.noRecentTx')}</p>
        ) : (
          <div className="divide-y divide-slate-800/80">
            {summary.recent_transactions.map((tx) => {
              const meta = getTxTypeMeta(tx.tx_type, t);
              return (
                <button
                  key={tx.id}
                  onClick={() => onEditTx(tx)}
                  className="w-full py-2.5 flex items-center justify-between text-left hover:bg-slate-800/40 px-2 -mx-2 rounded-xl transition"
                >
                  <div className="flex items-center gap-3 min-w-0">
                    <div className="w-9 h-9 rounded-xl bg-slate-800 flex items-center justify-center text-lg shrink-0">
                      {tx.category_icon || '📦'}
                    </div>
                    <div className="min-w-0">
                      <div className="flex items-center gap-1.5 text-sm font-medium text-white truncate">
                        <span className="truncate">{tx.merchant || tx.category_name || tr('未命名項目', 'Untitled', '無題')}</span>
                        {tx.branch && (
                          <span className="px-1.5 py-0.5 rounded bg-slate-800 text-[10px] font-normal text-slate-300 truncate max-w-28 shrink-0">
                            {tx.branch}
                          </span>
                        )}
                        {tx.tx_type && tx.tx_type !== 'expense' && (
                          <span className={`px-1.5 py-0.5 rounded text-[10px] font-medium ${meta.badgeClass}`}>
                            {meta.label}
                          </span>
                        )}
                      </div>
                      <div className="text-xs text-slate-400 flex items-center gap-1.5">
                        <span>{new Date(tx.occurred_at).toLocaleString(undefined, { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })}</span>
                        {tx.payment_method && <span>· {tx.payment_method}</span>}
                        <span className="px-1.5 py-0.2 rounded bg-slate-800 text-[10px] uppercase text-slate-400">
                          {tx.source}
                        </span>
                        {(tx.tags || []).slice(0, 2).map((tg) => (
                          <span key={tg} className="px-1.5 py-0.2 rounded bg-purple-500/15 text-[10px] text-purple-300">
                            #{tg}
                          </span>
                        ))}
                      </div>
                    </div>
                  </div>
                  <div className={`text-sm font-bold tabular-nums pl-2 ${meta.amountClass}`}>
                    {meta.prefix}
                    {formatMoney(tx.amount, tx.currency)}
                  </div>
                </button>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
};
