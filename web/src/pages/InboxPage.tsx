import React, { useEffect, useState } from 'react';
import {
  Ban,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  EyeOff,
  PlusCircle,
  RefreshCw,
  Search,
  Send,
  Trash2,
} from 'lucide-react';
import { api } from '../api/client';
import { useI18n } from '../i18n';
import type { Category, RawEvent, RawEventStatus } from '../types';
import type { QuickAddInitialData } from '../components/QuickAddModal';

interface InboxPageProps {
  refreshKey: number;
  apiKey: string;
  defaultCurrency: string;
  categories: Category[];
  initialStatus?: '' | RawEventStatus;
  onRescueEvent: (event: RawEvent, prefill: QuickAddInitialData) => void;
  onRefresh: () => void;
}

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

function statusLabel(status: RawEventStatus, tr: (zh: string, en: string, ja?: string) => string): string {
  switch (status) {
    case 'recorded':
      return tr('已記帳', 'Recorded', '記帳済');
    case 'reconciled':
      return tr('已對數', 'Reconciled', '照合済');
    case 'skipped':
      return tr('已略過', 'Skipped', 'スキップ');
    case 'duplicate':
      return tr('重覆', 'Duplicate', '重複');
    case 'needs_review':
      return tr('待確認', 'Needs Review', '要確認');
    default:
      return tr('處理中', 'Pending', '処理中');
  }
}

export const InboxPage: React.FC<InboxPageProps> = ({
  refreshKey,
  apiKey,
  defaultCurrency,
  categories,
  initialStatus = '',
  onRescueEvent,
  onRefresh,
}) => {
  const { t, tr } = useI18n();
  const statusTabs: { key: '' | RawEventStatus; label: string }[] = [
    { key: '', label: tr('全部', 'All', 'すべて') },
    { key: 'needs_review', label: tr('待確認', 'Needs Review', '要確認') },
    { key: 'skipped', label: tr('已略過', 'Skipped', 'スキップ') },
    { key: 'reconciled', label: tr('已對數', 'Reconciled', '照合済') },
    { key: 'duplicate', label: tr('重覆', 'Duplicate', '重複') },
    { key: 'recorded', label: tr('已記帳', 'Recorded', '記帳済') },
  ];
  const [statusFilter, setStatusFilter] = useState<'' | RawEventStatus>(initialStatus);

  useEffect(() => {
    setStatusFilter(initialStatus);
  }, [initialStatus]);
  const [events, setEvents] = useState<RawEvent[]>([]);
  const [loading, setLoading] = useState(true);
  const [sourceFilter, setSourceFilter] = useState('');
  const [searchQuery, setSearchQuery] = useState('');
  const [retryingId, setRetryingId] = useState<string | null>(null);
  const [batchBusy, setBatchBusy] = useState(false);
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
    `You spent 85.00 ${defaultCurrency || 'USD'} at Coffee Shop using Credit Card.`,
  );
  const [simSending, setSimSending] = useState(false);
  const [simMsg, setSimMsg] = useState('');

  useEffect(() => {
    let active = true;
    setLoading(true);
    api
      .listEvents({ status: statusFilter, source: sourceFilter, q: searchQuery })
      .then((res) => {
        if (active) setEvents(res);
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [statusFilter, sourceFilter, searchQuery, refreshKey]);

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
      setSimMsg(
        tr(
          `處理完成：狀態 = ${res.event.status}${res.event.skip_reason ? ` (${res.event.skip_reason})` : ''}`,
          `Done: status = ${res.event.status}${res.event.skip_reason ? ` (${res.event.skip_reason})` : ''}`,
          `完了：ステータス = ${res.event.status}${res.event.skip_reason ? ` (${res.event.skip_reason})` : ''}`,
        ),
      );
      onRefresh();
    } catch (err) {
      setSimMsg(`${tr('失敗', 'Failed', '失敗')}: ${err instanceof Error ? err.message : 'unknown error'}`);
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
      name: `${tr('快速黑名單', 'Quick Blacklist', 'クイックブラックリスト')}: ${kw}`,
      scope: ev.source === 'email' ? 'email' : ev.source === 'push' ? 'push' : 'all',
      rule_type: 'keyword_blacklist',
      pattern: kw,
      match_type: 'contains',
      priority: 15,
      enabled: true,
      action: { reason: tr('從 Inbox 一鍵加入黑名單', 'Quick blacklisted from Inbox', '受信ボックスから追加') },
    });
    setBlacklistEvId(null);
    setBlacklistKeyword('');
    setNotice(tr(`✅ 已將「${kw}」加入關鍵字黑名單`, `✅ Added "${kw}" to keyword blacklist`, `✅ 「${kw}」をブラックリストに追加しました`));
    setTimeout(() => setNotice(''), 3000);
  };

  const handleRescueClick = (ev: RawEvent) => {
    let parsed: {
      tx_type?: string;
      amount?: number;
      currency?: string;
      merchant?: string;
      branch?: string;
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
    const rawType = (parsed.tx_type || '').toLowerCase().trim();
    const txType =
      rawType === 'income' || rawType === 'refund' || rawType === 'transfer' || rawType === 'expense'
        ? rawType
        : 'expense';
    const matchedCat = categories.find(
      (c) =>
        parsed.category_suggestion &&
        c.name.toLowerCase() === parsed.category_suggestion.toLowerCase(),
    );
    onRescueEvent(ev, {
      tx_type: txType,
      amount: parsed.amount || undefined,
      currency: parsed.currency || defaultCurrency,
      merchant: parsed.merchant || '',
      branch: parsed.branch || '',
      category_id: matchedCat?.id || categories[0]?.id || '',
      payment_method: parsed.payment_method || ev.app_name || '',
      occurred_at: parsed.occurred_at || ev.created_at,
      note: '',
    });
  };

  const flashNotice = (text: string) => {
    setNotice(text);
    setTimeout(() => setNotice(''), 3500);
  };

  const handleRetryOne = async (ev: RawEvent) => {
    setRetryingId(ev.id);
    try {
      const res = await api.retryEvent(ev.id);
      const st = res.event.status;
      flashNotice(
        tr(
          `🔄 重試完成：狀態 = ${statusLabel(st, tr)}${res.event.skip_reason ? ` (${res.event.skip_reason})` : ''}`,
          `🔄 Retry done: ${statusLabel(st, tr)}${res.event.skip_reason ? ` (${res.event.skip_reason})` : ''}`,
          `🔄 再試行完了：${statusLabel(st, tr)}`,
        ),
      );
      onRefresh();
    } catch (err) {
      flashNotice(`❌ ${tr('重試失敗', 'Retry failed', '再試行失敗')}: ${err instanceof Error ? err.message : 'unknown'}`);
    } finally {
      setRetryingId(null);
    }
  };

  const handleRetryAllPending = async () => {
    setBatchBusy(true);
    try {
      const res = await api.retryPendingEvents();
      if (res.total === 0) {
        flashNotice(tr('目前無待確認事件需要重試', 'No pending events to retry', '再試行する未確認イベントはありません'));
      } else {
        flashNotice(
          tr(
            `🔄 已重試 ${res.total} 條：入帳 ${res.recorded + res.reconciled}、略過 ${res.skipped + res.duplicate}、仍待確認 ${res.needs_review}`,
            `🔄 Retried ${res.total}: ${res.recorded + res.reconciled} recorded, ${res.skipped + res.duplicate} skipped, ${res.needs_review} still pending`,
            `🔄 ${res.total} 件を再試行：記帳 ${res.recorded + res.reconciled}、スキップ ${res.skipped + res.duplicate}、要確認 ${res.needs_review}`,
          ),
        );
      }
      onRefresh();
    } catch (err) {
      flashNotice(`❌ ${tr('批次重試失敗', 'Batch retry failed', '一括再試行失敗')}: ${err instanceof Error ? err.message : 'unknown'}`);
    } finally {
      setBatchBusy(false);
    }
  };

  const handleDismiss = async (ev: RawEvent) => {
    try {
      await api.dismissEvent(ev.id);
      flashNotice(tr('✅ 已標記為略過', '✅ Marked as skipped', '✅ スキップ済みにしました'));
      onRefresh();
    } catch (err) {
      flashNotice(`❌ ${err instanceof Error ? err.message : 'unknown'}`);
    }
  };

  const handleClearByStatuses = async (statuses: string[], confirmMsg: string) => {
    if (!confirm(confirmMsg)) return;
    setBatchBusy(true);
    try {
      const res = await api.clearEvents(statuses);
      flashNotice(
        tr(
          `🗑️ 已清除 ${res.deleted_count} 條事件紀錄（已入帳嘅交易唔會受影響）`,
          `🗑️ Cleared ${res.deleted_count} event(s) (recorded transactions are unaffected)`,
          `🗑️ ${res.deleted_count} 件のイベントを削除しました（記帳済みの取引は保持されます）`,
        ),
      );
      onRefresh();
    } catch (err) {
      flashNotice(`❌ ${err instanceof Error ? err.message : 'unknown'}`);
    } finally {
      setBatchBusy(false);
    }
  };

  const handleDelete = async (id: string) => {
    if (!confirm(tr('刪除呢條原始事件紀錄？', 'Delete this raw event?', 'このイベントを削除しますか？'))) return;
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
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            disabled={batchBusy}
            onClick={handleRetryAllPending}
            className="flex items-center gap-1.5 px-3 py-2 rounded-xl bg-amber-500/15 hover:bg-amber-500/25 text-xs font-medium text-amber-300 border border-amber-500/30 disabled:opacity-50"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${batchBusy ? 'animate-spin' : ''}`} />
            {tr('重試全部待確認', 'Retry Pending', '未確認を一括再試行')}
          </button>
          <button
            type="button"
            disabled={batchBusy}
            onClick={() =>
              handleClearByStatuses(
                ['recorded', 'reconciled'],
                tr(
                  '一鍵刪除所有「已記帳 / 已對數」嘅原始事件紀錄？（唔會刪除已記帳嘅交易紀錄）',
                  'Delete all recorded & reconciled raw events? (Your saved transactions will NOT be affected.)',
                  '記帳済・照合済のイベント履歴をすべて削除しますか？（登録済みの取引自体は削除されません）',
                ),
              )
            }
            className="flex items-center gap-1.5 px-3 py-2 rounded-xl bg-slate-800 hover:bg-slate-700 text-xs font-medium text-slate-300 border border-slate-700 disabled:opacity-50"
          >
            <Trash2 className="w-3.5 h-3.5 text-emerald-400" />
            {tr('清除已記帳事件', 'Clear Recorded', '記帳済をクリア')}
          </button>
          <button
            type="button"
            disabled={batchBusy}
            onClick={() =>
              handleClearByStatuses(
                ['skipped', 'duplicate'],
                tr(
                  '一鍵刪除所有「已略過 / 重覆」嘅事件紀錄？',
                  'Delete all skipped & duplicate raw events?',
                  'スキップ・重複イベントをすべて削除しますか？',
                ),
              )
            }
            className="flex items-center gap-1.5 px-3 py-2 rounded-xl bg-slate-800 hover:bg-slate-700 text-xs font-medium text-slate-300 border border-slate-700 disabled:opacity-50"
          >
            <Trash2 className="w-3.5 h-3.5 text-slate-400" />
            {tr('清除已略過', 'Clear Skipped', 'スキップをクリア')}
          </button>
          <button
            onClick={() => setShowSim((v) => !v)}
            className="flex items-center gap-1.5 px-3 py-2 rounded-xl bg-slate-800 hover:bg-slate-700 text-xs font-medium text-emerald-300 border border-slate-700"
          >
            <Send className="w-3.5 h-3.5" />
            {tr('模擬器', 'Simulator', 'シミュレーター')}
          </button>
        </div>
      </div>

      {notice && (
        <div
          className={`fixed bottom-20 md:bottom-6 right-4 z-50 max-w-sm px-4 py-2.5 rounded-xl bg-slate-900/95 backdrop-blur-md shadow-xl shadow-black/40 text-xs font-medium border ${
            notice.startsWith('❌')
              ? 'text-red-300 border-red-500/40'
              : 'text-emerald-300 border-emerald-500/40'
          }`}
        >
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
            <div className="text-sm font-semibold text-emerald-300">
              {tr('測試 Push / Email Pipeline', 'Test Push / Email Pipeline', 'Push / メールパイプラインテスト')}
            </div>
            <div className="flex gap-1 bg-slate-950 p-1 rounded-xl border border-slate-800">
              <button
                type="button"
                onClick={() => {
                  setSimType('push');
                  setSimApp('BankApp');
                  setSimTitle('Payment Alert');
                  setSimBody(`You spent 85.00 ${defaultCurrency || 'USD'} at Coffee Shop using Credit Card.`);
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
                  setSimBody(`Date: 2026-12-01 12:30\nMerchant: Coffee Shop\nAmount: 85.00 ${defaultCurrency || 'USD'}`);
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
                {simType === 'email' ? tr('寄件人 (From)', 'Sender (From)', '差出人 (From)') : tr('App 名稱', 'App Name', 'アプリ名')}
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
                {simType === 'email' ? tr('電郵主旨 (Subject)', 'Subject', '件名') : tr('通知標題', 'Notification Title', '通知タイトル')}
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
              {simType === 'email' ? tr('電郵內容', 'Email Body', 'メール本文') : tr('通知內容', 'Notification Body', '通知本文')}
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
                {tr('填入廣告範例', 'Fill Promo Sample', '広告サンプルを入力')}
              </button>
              <button
                type="button"
                onClick={() => {
                  setSimTitle(simType === 'email' ? 'Transaction Receipt' : 'Payment Alert');
                  setSimBody(`You spent 85.00 ${defaultCurrency || 'USD'} at Coffee Shop using Credit Card.`);
                }}
                className="text-xs px-2.5 py-1 rounded-lg bg-slate-800 text-slate-300 hover:bg-slate-700"
              >
                {tr('填入消費範例', 'Fill Expense Sample', '支出サンプルを入力')}
              </button>
            </div>
            <button
              type="submit"
              disabled={simSending}
              className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400 disabled:opacity-50"
            >
              {simSending
                ? tr('發送中...', 'Sending...', '送信中...')
                : simType === 'email'
                  ? tr('發送測試 Email', 'Send Test Email', 'テストメール送信')
                  : tr('發送測試 Push', 'Send Test Push', 'テストPush送信')}
            </button>
          </div>
          {simMsg && <div className="text-xs text-sky-300 bg-sky-500/10 p-2.5 rounded-lg">{simMsg}</div>}
        </form>
      )}

      {/* Status Filter Tabs + Search/Source Filter */}
      <div className="space-y-2.5">
        <div className="flex gap-1.5 overflow-x-auto pb-1">
          {statusTabs.map((tabItem) => (
            <button
              key={tabItem.key || 'all'}
              onClick={() => setStatusFilter(tabItem.key)}
              className={`px-3.5 py-1.5 rounded-full text-xs font-medium whitespace-nowrap border transition ${
                statusFilter === tabItem.key
                  ? 'bg-emerald-500/20 border-emerald-500 text-emerald-300'
                  : 'bg-slate-900 border-slate-800 text-slate-400 hover:text-slate-200'
              }`}
            >
              {tabItem.label}
            </button>
          ))}
        </div>

        <div className="flex flex-col sm:flex-row gap-2">
          <div className="relative flex-1">
            <Search className="w-4 h-4 text-slate-500 absolute left-3 top-1/2 -translate-y-1/2" />
            <input
              type="text"
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder={tr('搜尋 App / 寄件人 / 內容 / 略過原因...', 'Search app / sender / payload / reason...', 'アプリ / 差出人 / 内容 / 理由を検索...')}
              className="w-full pl-9 pr-3 py-2 rounded-xl bg-slate-900 border border-slate-800 text-xs text-white"
            />
          </div>
          <select
            value={sourceFilter}
            onChange={(e) => setSourceFilter(e.target.value)}
            className="px-3 py-2 rounded-xl bg-slate-900 border border-slate-800 text-xs text-slate-200"
          >
            <option value="">{tr('全部來源', 'All Sources', '全ソース')}</option>
            <option value="push">Push</option>
            <option value="email">Email</option>
          </select>
        </div>
      </div>

      {/* Events List */}
      <div className="space-y-2.5">
        {loading ? (
          <div className="p-8 text-center text-sm text-slate-500 bg-slate-900 rounded-2xl border border-slate-800">
            {tr('載入中...', 'Loading...', '読み込み中...')}
          </div>
        ) : events.length === 0 ? (
          <div className="p-8 text-center text-sm text-slate-500 bg-slate-900 rounded-2xl border border-slate-800">
            {tr('呢個分類暫時無事件紀錄', 'No events in this category yet', 'このカテゴリのイベントはありません')}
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
                        {statusLabel(ev.status, tr)}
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
                      <div className="text-xs text-amber-300/90">{tr('原因', 'Reason', '理由')}: {ev.skip_reason}</div>
                    )}
                    <div className="text-xs text-slate-300 line-clamp-2 break-all">
                      {ev.raw_payload}
                    </div>
                  </div>

                  <div className="flex flex-wrap items-center justify-end gap-1.5 shrink-0">
                    {ev.status !== 'recorded' && ev.status !== 'reconciled' ? (
                      <>
                        <button
                          type="button"
                          disabled={retryingId === ev.id}
                          onClick={() => handleRetryOne(ev)}
                          title={tr('用最新 LLM / 規則重試解析', 'Retry with current LLM & rules', '最新のLLM・ルールで再試行')}
                          className="flex items-center gap-1 px-2.5 py-1.5 rounded-xl bg-sky-500/20 text-sky-300 hover:bg-sky-500/30 text-xs font-medium border border-sky-500/30 disabled:opacity-50"
                        >
                          <RefreshCw className={`w-3.5 h-3.5 ${retryingId === ev.id ? 'animate-spin' : ''}`} />
                          {retryingId === ev.id ? tr('重試中', 'Retrying', '再試行中') : tr('重試', 'Retry', '再試行')}
                        </button>
                        <button
                          onClick={() => handleRescueClick(ev)}
                          className="flex items-center gap-1 px-2.5 py-1.5 rounded-xl bg-emerald-500/20 text-emerald-300 hover:bg-emerald-500/30 text-xs font-medium border border-emerald-500/30"
                        >
                          <PlusCircle className="w-3.5 h-3.5" />
                          {tr('補記', 'Rescue', '記帳')}
                        </button>
                        {ev.status === 'needs_review' && (
                          <button
                            type="button"
                            onClick={() => handleDismiss(ev)}
                            title={tr('標記為略過 (忽略)', 'Dismiss (mark as skipped)', 'スキップ扱いにする')}
                            className="p-1.5 rounded-lg text-slate-400 hover:text-slate-200 hover:bg-slate-800"
                          >
                            <EyeOff className="w-4 h-4" />
                          </button>
                        )}
                      </>
                    ) : (
                      <span className="flex items-center gap-1 text-xs text-emerald-400 px-2 py-1">
                        <CheckCircle2 className="w-3.5 h-3.5" />
                        {ev.status === 'reconciled' ? tr('已對數', 'Reconciled', '照合済') : tr('已入帳', 'Recorded', '記帳済')}
                      </span>
                    )}
                    <button
                      title={tr('加入關鍵字黑名單', 'Add to keyword blacklist', 'ブラックリストに追加')}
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
                      placeholder={tr('輸入要自動略過嘅關鍵字...', 'Enter keyword to auto-skip...', '自動スキップするキーワードを入力...')}
                      className="flex-1 min-w-40 px-2.5 py-1.5 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
                    />
                    <button
                      type="button"
                      onClick={() => submitInlineBlacklist(ev)}
                      className="px-3 py-1.5 rounded-lg bg-amber-500 text-slate-950 font-semibold text-xs hover:bg-amber-400"
                    >
                      {tr('加入黑名單', 'Add Blacklist', '追加')}
                    </button>
                    <button
                      type="button"
                      onClick={() => setBlacklistEvId(null)}
                      className="px-2.5 py-1.5 rounded-lg bg-slate-800 text-slate-300 text-xs hover:bg-slate-700"
                    >
                      {tr('取消', 'Cancel', 'キャンセル')}
                    </button>
                  </div>
                )}

                {isOpen && (
                  <div className="pt-2 border-t border-slate-800 space-y-2 text-xs">
                    <div>
                      <div className="text-slate-400 mb-1">{tr('原始 Payload：', 'Raw Payload:', '生ペイロード:')}</div>
                      <pre className="p-2.5 rounded-xl bg-slate-950 text-slate-300 overflow-x-auto whitespace-pre-wrap break-all">
                        {ev.raw_payload}
                      </pre>
                    </div>
                    {ev.llm_result_json && (
                      <div>
                        <div className="text-slate-400 mb-1">
                          {tr('LLM 輸出', 'LLM Output', 'LLM 出力')} (Confidence: {ev.confidence.toFixed(2)}):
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
