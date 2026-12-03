import React, { useEffect, useState } from 'react';
import { Ban, CheckCircle2, ChevronDown, ChevronUp, PlusCircle, Send, Trash2 } from 'lucide-react';
import { api } from '../api/client';
import { useI18n } from '../i18n';
import type { Category, RawEvent, RawEventStatus } from '../types';
import type { QuickAddInitialData } from '../components/QuickAddModal';

interface InboxPageProps {
  refreshKey: number;
  apiKey: string;
  defaultCurrency: string;
  categories: Category[];
  onRescueEvent: (event: RawEvent, prefill: QuickAddInitialData) => void;
  onRefresh: () => void;
}

const STATUS_TABS: { key: '' | RawEventStatus; label: string }[] = [
  { key: '', label: '全部' },
  { key: 'needs_review', label: '待確認' },
  { key: 'skipped', label: '已略過 (Skipped)' },
  { key: 'reconciled', label: '已對數' },
  { key: 'duplicate', label: '重覆' },
  { key: 'recorded', label: '已記帳' },
];

function statusBadge(status: RawEventStatus) {
  switch (status) {
    case 'recorded':
      return 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30';
    case 'reconciled':
      return 'bg-sky-500/15 text-sky-300 border-sky-500/30';
    case 'skipped':
      return 'bg-slate-700/60 text-slate-300 border-slate-600';
    case 'duplicate':
      return 'bg-purple-500/15 text-purple-300 border-purple-500/30';
    case 'needs_review':
      return 'bg-amber-500/15 text-amber-300 border-amber-500/30';
    default:
      return 'bg-slate-800 text-slate-400 border-slate-700';
  }
}

function statusLabel(status: RawEventStatus): string {
  switch (status) {
    case 'recorded':
      return '已記帳';
    case 'reconciled':
      return '已對數';
    case 'skipped':
      return '已略過';
    case 'duplicate':
      return '重覆';
    case 'needs_review':
      return '待確認';
    default:
      return '處理中';
  }
}

export const InboxPage: React.FC<InboxPageProps> = ({
  refreshKey,
  apiKey,
  defaultCurrency,
  categories,
  onRescueEvent,
  onRefresh,
}) => {
  const { t } = useI18n();
  const [statusFilter, setStatusFilter] = useState<'' | RawEventStatus>('');
  const [events, setEvents] = useState<RawEvent[]>([]);
  const [loading, setLoading] = useState(true);
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const [blacklistEvId, setBlacklistEvId] = useState<string | null>(null);
  const [blacklistKeyword, setBlacklistKeyword] = useState('');
  const [notice, setNotice] = useState('');

  // Simulator state (Push + Email)
  const [showSim, setShowSim] = useState(false);
  const [simType, setSimType] = useState<'push' | 'email'>('push');
  const [simApp, setSimApp] = useState('BankApp');
  const [simTitle, setSimTitle] = useState('Payment Alert');
  const [simBody, setSimBody] = useState(
    `You spent 85.00 ${defaultCurrency || 'USD'} at Starbucks using Credit Card.`,
  );
  const [simSending, setSimSending] = useState(false);
  const [simMsg, setSimMsg] = useState('');

  useEffect(() => {
    let active = true;
    setLoading(true);
    api
      .listEvents({ status: statusFilter })
      .then((res) => {
        if (active) setEvents(res);
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [statusFilter, refreshKey]);

  const handleSimulate = async (e: React.FormEvent) => {
    e.preventDefault();
    setSimSending(true);
    setSimMsg('');
    try {
      const res =
        simType === 'email'
          ? await api.simulateEmail(apiKey, {
              from: simApp,
              subject: simTitle,
              body: simBody,
            })
          : await api.simulatePush(apiKey, {
              app: simApp,
              title: simTitle,
              body: simBody,
            });
      setSimMsg(`處理完成：狀態 = ${res.event.status}${res.event.skip_reason ? ` (${res.event.skip_reason})` : ''}`);
      onRefresh();
    } catch (err) {
      setSimMsg(`失敗：${err instanceof Error ? err.message : 'unknown error'}`);
    } finally {
      setSimSending(false);
    }
  };

  const openInlineBlacklist = (ev: RawEvent) => {
    setBlacklistEvId(ev.id);
    setBlacklistKeyword(ev.app_name || '');
  };

  const submitInlineBlacklist = async (ev: RawEvent) => {
    const kw = blacklistKeyword.trim();
    if (!kw) return;
    await api.createRule({
      name: `快速黑名單: ${kw}`,
      scope: ev.source === 'email' ? 'email' : ev.source === 'push' ? 'push' : 'all',
      rule_type: 'keyword_blacklist',
      pattern: kw,
      match_type: 'contains',
      priority: 15,
      enabled: true,
      action: { reason: '從 Inbox 一鍵加入黑名單' },
    });
    setBlacklistEvId(null);
    setBlacklistKeyword('');
    setNotice(`✅ 已將「${kw}」加入關鍵字黑名單`);
    setTimeout(() => setNotice(''), 3000);
  };

  const handleRescueClick = (ev: RawEvent) => {
    let parsed: {
      amount?: number;
      currency?: string;
      merchant?: string;
      payment_method?: string;
      occurred_at?: string;
      category_suggestion?: string;
    } = {};
    if (ev.llm_result_json) {
      try {
        parsed = JSON.parse(ev.llm_result_json);
      } catch {
        // ignore
      }
    }
    const matchedCat = categories.find(
      (c) =>
        parsed.category_suggestion &&
        c.name.toLowerCase() === parsed.category_suggestion.toLowerCase(),
    );
    onRescueEvent(ev, {
      amount: parsed.amount || undefined,
      currency: parsed.currency || defaultCurrency,
      merchant: parsed.merchant || '',
      category_id: matchedCat?.id || categories[0]?.id || '',
      payment_method: parsed.payment_method || ev.app_name || '',
      occurred_at: parsed.occurred_at || ev.created_at,
      note: '',
    });
  };

  const handleDelete = async (id: string) => {
    if (!confirm('刪除呢條原始事件紀錄？')) return;
    await api.deleteEvent(id);
    onRefresh();
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h1 className="text-xl font-bold text-white">{t('inbox.title')}</h1>
          <p className="text-xs text-slate-400">{t('inbox.subtitle')}</p>
        </div>
        <button
          onClick={() => setShowSim((v) => !v)}
          className="flex items-center gap-1.5 px-3 py-2 rounded-xl bg-slate-800 hover:bg-slate-700 text-xs font-medium text-emerald-300 border border-slate-700"
        >
          <Send className="w-3.5 h-3.5" />
          測試 Push / Email 模擬器
        </button>
      </div>

      {notice && (
        <div className="px-3.5 py-2.5 rounded-xl bg-emerald-500/15 border border-emerald-500/30 text-emerald-300 text-xs font-medium">
          {notice}
        </div>
      )}

      {/* Simulator Drawer */}
      {showSim && (
        <form
          onSubmit={handleSimulate}
          className="p-4 rounded-2xl bg-slate-900 border border-emerald-500/30 space-y-3"
        >
          <div className="flex items-center justify-between">
            <div className="text-sm font-semibold text-emerald-300">測試 Push / Email Pipeline</div>
            <div className="flex gap-1 bg-slate-950 p-1 rounded-xl border border-slate-800">
              <button
                type="button"
                onClick={() => {
                  setSimType('push');
                  setSimApp('BankApp');
                  setSimTitle('Payment Alert');
                  setSimBody(`You spent 85.00 ${defaultCurrency || 'USD'} at Starbucks using Credit Card.`);
                }}
                className={`px-2.5 py-1 rounded-lg text-xs ${
                  simType === 'push' ? 'bg-emerald-500 text-slate-950 font-semibold' : 'text-slate-400'
                }`}
              >
                Push
              </button>
              <button
                type="button"
                onClick={() => {
                  setSimType('email');
                  setSimApp('alerts@bank.example.com');
                  setSimTitle('Transaction Receipt');
                  setSimBody(`Date: 2026-12-01 12:30\nMerchant: Starbucks\nAmount: 85.00 ${defaultCurrency || 'USD'}`);
                }}
                className={`px-2.5 py-1 rounded-lg text-xs ${
                  simType === 'email' ? 'bg-emerald-500 text-slate-950 font-semibold' : 'text-slate-400'
                }`}
              >
                Email
              </button>
            </div>
          </div>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
            <div>
              <label className="block text-xs text-slate-400 mb-1">
                {simType === 'email' ? '寄件人 (From)' : 'App 名稱'}
              </label>
              <input
                type="text"
                value={simApp}
                onChange={(e) => setSimApp(e.target.value)}
                className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>
            <div>
              <label className="block text-xs text-slate-400 mb-1">
                {simType === 'email' ? '電郵主旨 (Subject)' : '通知標題'}
              </label>
              <input
                type="text"
                value={simTitle}
                onChange={(e) => setSimTitle(e.target.value)}
                className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>
          </div>
          <div>
            <label className="block text-xs text-slate-400 mb-1">
              {simType === 'email' ? '電郵內容' : '通知內容'}
            </label>
            <textarea
              rows={2}
              value={simBody}
              onChange={(e) => setSimBody(e.target.value)}
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
            />
          </div>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex gap-2">
              <button
                type="button"
                onClick={() => {
                  setSimTitle('Special Promo');
                  setSimBody('Limited time 20% off coupon campaign! Click to claim your discount.');
                }}
                className="text-xs px-2.5 py-1 rounded-lg bg-slate-800 text-slate-300 hover:bg-slate-700"
              >
                填入廣告範例
              </button>
              <button
                type="button"
                onClick={() => {
                  setSimTitle(simType === 'email' ? 'Transaction Receipt' : 'Payment Alert');
                  setSimBody(`You spent 85.00 ${defaultCurrency || 'USD'} at Starbucks using Credit Card.`);
                }}
                className="text-xs px-2.5 py-1 rounded-lg bg-slate-800 text-slate-300 hover:bg-slate-700"
              >
                填入消費範例
              </button>
            </div>
            <button
              type="submit"
              disabled={simSending}
              className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400 disabled:opacity-50"
            >
              {simSending ? '發送中...' : simType === 'email' ? '發送測試 Email' : '發送測試 Push'}
            </button>
          </div>
          {simMsg && <div className="text-xs text-sky-300 bg-sky-500/10 p-2.5 rounded-lg">{simMsg}</div>}
        </form>
      )}

      {/* Status Filter Tabs */}
      <div className="flex gap-1.5 overflow-x-auto pb-1">
        {STATUS_TABS.map((t) => (
          <button
            key={t.key || 'all'}
            onClick={() => setStatusFilter(t.key)}
            className={`px-3.5 py-1.5 rounded-full text-xs font-medium whitespace-nowrap border transition ${
              statusFilter === t.key
                ? 'bg-emerald-500/20 border-emerald-500 text-emerald-300'
                : 'bg-slate-900 border-slate-800 text-slate-400 hover:text-slate-200'
            }`}
          >
            {t.label}
          </button>
        ))}
      </div>

      {/* Events List */}
      <div className="space-y-2.5">
        {loading ? (
          <div className="p-8 text-center text-sm text-slate-500 bg-slate-900 rounded-2xl border border-slate-800">
            載入中...
          </div>
        ) : events.length === 0 ? (
          <div className="p-8 text-center text-sm text-slate-500 bg-slate-900 rounded-2xl border border-slate-800">
            呢個分類暫時無事件紀錄
          </div>
        ) : (
          events.map((ev) => {
            const isOpen = Boolean(expanded[ev.id]);
            return (
              <div
                key={ev.id}
                className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-2.5"
              >
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span
                        className={`px-2 py-0.5 rounded-full text-[11px] font-medium border ${statusBadge(ev.status)}`}
                      >
                        {statusLabel(ev.status)}
                      </span>
                      <span className="text-xs font-semibold text-slate-200">
                        {ev.app_name || ev.source}
                      </span>
                      <span className="text-xs text-slate-500">
                        {new Date(ev.created_at).toLocaleString()}
                      </span>
                      {ev.llm_provider && (
                        <span className="text-[11px] text-slate-500">· {ev.llm_provider}</span>
                      )}
                    </div>
                    {ev.skip_reason && (
                      <div className="text-xs text-amber-300/90">原因：{ev.skip_reason}</div>
                    )}
                    <div className="text-xs text-slate-300 line-clamp-2 break-all">
                      {ev.raw_payload}
                    </div>
                  </div>

                  <div className="flex items-center gap-1.5 shrink-0">
                    {ev.status !== 'recorded' && ev.status !== 'reconciled' ? (
                      <button
                        onClick={() => handleRescueClick(ev)}
                        className="flex items-center gap-1 px-2.5 py-1.5 rounded-xl bg-emerald-500/20 text-emerald-300 hover:bg-emerald-500/30 text-xs font-medium border border-emerald-500/30"
                      >
                        <PlusCircle className="w-3.5 h-3.5" />
                        補記
                      </button>
                    ) : (
                      <span className="flex items-center gap-1 text-xs text-emerald-400 px-2 py-1">
                        <CheckCircle2 className="w-3.5 h-3.5" />
                        {ev.status === 'reconciled' ? '已對數' : '已入帳'}
                      </span>
                    )}
                    <button
                      title="加入關鍵字黑名單"
                      onClick={() => openInlineBlacklist(ev)}
                      className="p-1.5 rounded-lg text-slate-400 hover:text-amber-300 hover:bg-slate-800"
                    >
                      <Ban className="w-4 h-4" />
                    </button>
                    <button
                      onClick={() => setExpanded((prev) => ({ ...prev, [ev.id]: !isOpen }))}
                      className="p-1.5 rounded-lg text-slate-400 hover:text-white hover:bg-slate-800"
                    >
                      {isOpen ? <ChevronUp className="w-4 h-4" /> : <ChevronDown className="w-4 h-4" />}
                    </button>
                    <button
                      onClick={() => handleDelete(ev.id)}
                      className="p-1.5 rounded-lg text-slate-500 hover:text-red-400 hover:bg-slate-800"
                    >
                      <Trash2 className="w-4 h-4" />
                    </button>
                  </div>
                </div>

                {blacklistEvId === ev.id && (
                  <div className="pt-2 border-t border-slate-800 flex flex-wrap items-center gap-2">
                    <input
                      type="text"
                      value={blacklistKeyword}
                      onChange={(e) => setBlacklistKeyword(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter') {
                          e.preventDefault();
                          submitInlineBlacklist(ev);
                        }
                      }}
                      placeholder="輸入要自動略過嘅關鍵字..."
                      className="flex-1 min-w-40 px-2.5 py-1.5 rounded-lg bg-slate-950 border border-slate-700 text-xs text-white"
                    />
                    <button
                      type="button"
                      onClick={() => submitInlineBlacklist(ev)}
                      className="px-3 py-1.5 rounded-lg bg-amber-500 text-slate-950 font-semibold text-xs hover:bg-amber-400"
                    >
                      加入黑名單
                    </button>
                    <button
                      type="button"
                      onClick={() => setBlacklistEvId(null)}
                      className="px-2.5 py-1.5 rounded-lg bg-slate-800 text-slate-300 text-xs hover:bg-slate-700"
                    >
                      取消
                    </button>
                  </div>
                )}

                {isOpen && (
                  <div className="pt-2 border-t border-slate-800 space-y-2 text-xs">
                    <div>
                      <div className="text-slate-400 mb-1">原始 Payload：</div>
                      <pre className="p-2.5 rounded-xl bg-slate-950 text-slate-300 overflow-x-auto whitespace-pre-wrap break-all">
                        {ev.raw_payload}
                      </pre>
                    </div>
                    {ev.llm_result_json && (
                      <div>
                        <div className="text-slate-400 mb-1">
                          LLM 輸出（Confidence: {ev.confidence.toFixed(2)}）：
                        </div>
                        <pre className="p-2.5 rounded-xl bg-slate-950 text-emerald-300 overflow-x-auto whitespace-pre-wrap break-all">
                          {ev.llm_result_json}
                        </pre>
                      </div>
                    )}
                  </div>
                )}
              </div>
            );
          })
        )}
      </div>
    </div>
  );
};
