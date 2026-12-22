import React, { useEffect, useMemo, useRef, useState } from 'react';
import { CheckCircle2, CheckSquare, Download, RotateCcw, Search, SlidersHorizontal, Square, Trash2, Upload } from 'lucide-react';
import { api } from '../api/client';
import { useI18n } from '../i18n';
import type { Category, Transaction, TransactionSummary, TxType } from '../types';
import { formatMoney, getTxTypeMeta } from './DashboardPage';

interface TransactionsPageProps {
  refreshKey: number;
  categories: Category[];
  paymentMethods?: string[];
  commonTags?: string[];
  defaultCurrency?: string;
  initialCategoryId?: string;
  initialMonth?: string;
  initialFromDate?: string;
  initialToDate?: string;
  onEditTx: (tx: Transaction) => void;
  onRefresh?: () => void;
  onOpenCSVImport?: () => void;
}

const PAGE_SIZE = 100;

export const TransactionsPage: React.FC<TransactionsPageProps> = ({
  refreshKey,
  categories,
  paymentMethods = [],
  commonTags = [],
  defaultCurrency = 'USD',
  initialCategoryId = '',
  initialMonth = '',
  initialFromDate = '',
  initialToDate = '',
  onEditTx,
  onRefresh,
  onOpenCSVImport,
}) => {
  const { t, tr } = useI18n();
  const [txs, setTxs] = useState<Transaction[]>([]);
  const [serverSummary, setServerSummary] = useState<TransactionSummary | null>(null);
  const [selectMode, setSelectMode] = useState(false);
  const [selectedIds, setSelectedIds] = useState<string[]>([]);
  const [bulkCatId, setBulkCatId] = useState('');
  const [bulkTag, setBulkTag] = useState('');
  const [bulkBusy, setBulkBusy] = useState(false);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [hasMore, setHasMore] = useState(false);
  const [query, setQuery] = useState('');
  const [debouncedQuery, setDebouncedQuery] = useState('');
  const [tag, setTag] = useState('');
  const [debouncedTag, setDebouncedTag] = useState('');
  const [month, setMonth] = useState(initialMonth);
  const [fromDate, setFromDate] = useState(initialFromDate);
  const [toDate, setToDate] = useState(initialToDate);
  const [categoryId, setCategoryId] = useState(initialCategoryId);
  const [paymentMethod, setPaymentMethod] = useState('');
  const [reconciled, setReconciled] = useState('');
  const [source, setSource] = useState('');
  const [txType, setTxType] = useState<'' | TxType>('');
  const [sort, setSort] = useState('date_desc');
  const [showMobileFilters, setShowMobileFilters] = useState(
    Boolean(initialCategoryId || initialMonth || initialFromDate || initialToDate),
  );
  const reqGenRef = useRef(0);

  useEffect(() => {
    if (initialCategoryId) setCategoryId(initialCategoryId);
  }, [initialCategoryId]);

  useEffect(() => {
    if (initialMonth !== undefined) setMonth(initialMonth);
  }, [initialMonth]);

  useEffect(() => {
    if (initialFromDate !== undefined) setFromDate(initialFromDate);
  }, [initialFromDate]);

  useEffect(() => {
    if (initialToDate !== undefined) setToDate(initialToDate);
  }, [initialToDate]);

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebouncedQuery(query);
      setDebouncedTag(tag);
    }, 250);
    return () => window.clearTimeout(timer);
  }, [query, tag]);

  useEffect(() => {
    let active = true;
    const gen = ++reqGenRef.current;
    setLoading(true);
    const baseFilter = {
      month: fromDate || toDate ? '' : month,
      from_date: fromDate,
      to_date: toDate,
      category_id: categoryId,
      payment_method: paymentMethod,
      reconciled,
      source,
      tx_type: txType,
      tag: debouncedTag,
      q: debouncedQuery,
    };
    Promise.all([
      api.listTransactions({
        ...baseFilter,
        sort,
        limit: PAGE_SIZE,
        offset: 0,
      }),
      api.getTransactionsSummary(baseFilter).catch(() => null),
    ])
      .then(([res, sum]) => {
        if (active && reqGenRef.current === gen) {
          setTxs(res);
          setHasMore(res.length === PAGE_SIZE);
          setServerSummary(sum);
        }
      })
      .finally(() => {
        if (active && reqGenRef.current === gen) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [month, fromDate, toDate, categoryId, paymentMethod, reconciled, source, txType, debouncedTag, debouncedQuery, sort, refreshKey]);

  const loadMore = async () => {
    if (loadingMore || !hasMore) return;
    const gen = reqGenRef.current;
    setLoadingMore(true);
    try {
      const next = await api.listTransactions({
        month: fromDate || toDate ? '' : month,
        from_date: fromDate,
        to_date: toDate,
        category_id: categoryId,
        payment_method: paymentMethod,
        reconciled,
        source,
        tx_type: txType,
        tag: debouncedTag,
        q: debouncedQuery,
        sort,
        limit: PAGE_SIZE,
        offset: txs.length,
      });
      if (reqGenRef.current === gen) {
        setTxs((prev) => [...prev, ...next]);
        setHasMore(next.length === PAGE_SIZE);
      }
    } finally {
      if (reqGenRef.current === gen) setLoadingMore(false);
    }
  };

  const fallbackNetSpend = txs.reduce((sum, tx) => {
    if (tx.tx_type === 'income' || tx.tx_type === 'transfer') return sum;
    return tx.tx_type === 'refund' ? sum - tx.amount : sum + tx.amount;
  }, 0);
  const fallbackIncomeTotal = txs.reduce((sum, tx) => (tx.tx_type === 'income' ? sum + tx.amount : sum), 0);
  const totalCount = serverSummary ? serverSummary.count : txs.length;
  const netSpend = serverSummary ? serverSummary.net_spend : fallbackNetSpend;
  const incomeTotal = serverSummary ? serverSummary.income_total : fallbackIncomeTotal;
  const displayCurrency = txs[0]?.currency || defaultCurrency || 'USD';
  const activeExtraFilterCount = [tag, month, fromDate, toDate, categoryId, paymentMethod, reconciled, source, txType].filter(Boolean).length;
  const hasFilters = Boolean(query || activeExtraFilterCount > 0 || sort !== 'date_desc');

  const clearFilters = () => {
    setQuery('');
    setTag('');
    setMonth('');
    setFromDate('');
    setToDate('');
    setCategoryId('');
    setPaymentMethod('');
    setReconciled('');
    setSource('');
    setTxType('');
    setSort('date_desc');
  };

  const groupedByDate = useMemo(() => {
    const groups: Array<{ dateKey: string; label: string; dayNetSpend: number; items: Transaction[] }> = [];
    const map = new Map<string, { dateKey: string; label: string; dayNetSpend: number; items: Transaction[] }>();
    for (const tx of txs) {
      const dt = new Date(tx.occurred_at);
      const y = dt.getFullYear();
      const m = String(dt.getMonth() + 1).padStart(2, '0');
      const d = String(dt.getDate()).padStart(2, '0');
      const dateKey = Number.isNaN(dt.getTime()) ? 'unknown' : `${y}-${m}-${d}`;
      let g = map.get(dateKey);
      if (!g) {
        const label =
          dateKey === 'unknown'
            ? tr('未知日期', 'Unknown Date', '日付不明')
            : dt.toLocaleDateString(undefined, {
                year: 'numeric',
                month: 'short',
                day: 'numeric',
                weekday: 'short',
              });
        g = { dateKey, label, dayNetSpend: 0, items: [] };
        map.set(dateKey, g);
        groups.push(g);
      }
      g.items.push(tx);
      if (tx.tx_type !== 'income' && tx.tx_type !== 'transfer') {
        g.dayNetSpend += tx.tx_type === 'refund' ? -tx.amount : tx.amount;
      }
    }
    return groups;
  }, [txs]);

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-xl font-bold text-white">{t('tx.title')}</h1>
        <div className="flex flex-wrap items-center gap-2 sm:gap-3">
          <span className="text-xs text-slate-400">
            {tr(`${totalCount} 筆`, `${totalCount} items`, `${totalCount} 件`)} · {tr('淨支出', 'Net Spend', '純支出')} {formatMoney(netSpend, displayCurrency)}
            {incomeTotal > 0 ? ` · ${t('tx.type.income')} ${formatMoney(incomeTotal, displayCurrency)}` : ''}
          </span>
          <button
            type="button"
            onClick={() => {
              setSelectMode((v) => !v);
              setSelectedIds([]);
            }}
            className={`flex items-center gap-1 px-2.5 py-1.5 rounded-xl border text-xs font-medium transition ${
              selectMode
                ? 'bg-emerald-500/20 border-emerald-500/40 text-emerald-300'
                : 'bg-slate-800 hover:bg-slate-700 text-slate-200 border-slate-700'
            }`}
          >
            <CheckSquare className="w-3.5 h-3.5" />
            {selectMode ? tr('完成多選', 'Done', '完了') : tr('多選', 'Select', '複数選択')}
          </button>
          {onOpenCSVImport && (
            <button
              type="button"
              onClick={onOpenCSVImport}
              className="flex items-center gap-1 px-2.5 py-1.5 rounded-xl bg-slate-800 hover:bg-slate-700 text-xs font-medium text-sky-300 border border-slate-700"
            >
              <Upload className="w-3.5 h-3.5" /> {t('tx.importCsv')}
            </button>
          )}
          <button
            type="button"
            onClick={() =>
              api.downloadTransactionsCSV({
                month: fromDate || toDate ? '' : month,
                from_date: fromDate,
                to_date: toDate,
                category_id: categoryId,
                payment_method: paymentMethod,
                reconciled,
                source,
                tx_type: txType,
                tag,
                q: query,
                sort,
              })
            }
            className="flex items-center gap-1 px-2.5 py-1.5 rounded-xl bg-slate-800 hover:bg-slate-700 text-xs font-medium text-emerald-300 border border-slate-700"
          >
            <Download className="w-3.5 h-3.5" /> {t('tx.exportCsv')}
          </button>
        </div>
      </div>

      {/* Filters (compact on mobile with expandable filter drawer) */}
      <div className="space-y-2">
        <div className="flex gap-2">
          <div className="relative flex-1">
            <Search className="w-4 h-4 text-slate-500 absolute left-3 top-1/2 -translate-y-1/2" />
            <input
              type="text"
              placeholder={t('tx.searchPlaceholder')}
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              className="w-full pl-9 pr-3 py-2 rounded-xl bg-slate-900 border border-slate-800 text-sm text-white focus:outline-none focus:border-emerald-500"
            />
          </div>
          <button
            type="button"
            onClick={() => setShowMobileFilters((v) => !v)}
            className={`sm:hidden inline-flex items-center gap-1.5 px-3 py-2 rounded-xl border text-xs font-medium shrink-0 transition ${
              showMobileFilters || activeExtraFilterCount > 0
                ? 'bg-emerald-500/15 border-emerald-500/40 text-emerald-300'
                : 'bg-slate-900 border-slate-800 text-slate-300'
            }`}
          >
            <SlidersHorizontal className="w-3.5 h-3.5" />
            {tr('篩選', 'Filters', '絞込')}
            {activeExtraFilterCount > 0 && (
              <span className="px-1.5 py-0.5 rounded-full bg-emerald-500 text-slate-950 text-[10px] font-bold leading-none">
                {activeExtraFilterCount}
              </span>
            )}
          </button>
        </div>

        <div className={`${showMobileFilters ? 'grid' : 'hidden'} sm:grid grid-cols-2 sm:grid-cols-5 gap-2`}>
          <input
            type="text"
            placeholder={t('tx.tagPlaceholder')}
            value={tag}
            onChange={(e) => setTag(e.target.value)}
            className="px-3 py-2 rounded-xl bg-slate-900 border border-slate-800 text-sm text-white focus:outline-none focus:border-emerald-500"
          />
          <select
            value={categoryId}
            onChange={(e) => setCategoryId(e.target.value)}
            className="px-3 py-2 rounded-xl bg-slate-900 border border-slate-800 text-sm text-slate-200 focus:outline-none focus:border-emerald-500"
          >
            <option value="">{t('tx.allCategories')}</option>
            {categories.map((c) => (
              <option key={c.id} value={c.id}>
                {c.icon} {c.name}
              </option>
            ))}
          </select>
          <input
            type="month"
            value={month}
            onChange={(e) => {
              setMonth(e.target.value);
              if (e.target.value) {
                setFromDate('');
                setToDate('');
              }
            }}
            className="px-2.5 py-2 rounded-xl bg-slate-900 border border-slate-800 text-sm text-slate-200 focus:outline-none focus:border-emerald-500"
          />
          <select
            value={source}
            onChange={(e) => setSource(e.target.value)}
            className="px-2.5 py-2 rounded-xl bg-slate-900 border border-slate-800 text-sm text-slate-200 focus:outline-none focus:border-emerald-500"
          >
            <option value="">{t('tx.allSources')}</option>
            <option value="manual">Manual</option>
            <option value="push">Push</option>
            <option value="email">Email</option>
            <option value="csv">CSV</option>
            <option value="recurring">Recurring</option>
            <option value="telegram">Telegram</option>
          </select>
          <select
            value={txType}
            onChange={(e) => setTxType(e.target.value as '' | TxType)}
            className="px-3 py-2 rounded-xl bg-slate-900 border border-slate-800 text-sm text-slate-200 focus:outline-none focus:border-emerald-500"
          >
            <option value="">{t('tx.allTypes')}</option>
            <option value="expense">{t('tx.type.expense')}</option>
            <option value="income">{t('tx.type.income')}</option>
            <option value="refund">{t('tx.type.refund')}</option>
            <option value="transfer">{t('tx.type.transfer')}</option>
          </select>
          <input
            type="date"
            aria-label="From date"
            value={fromDate}
            onChange={(e) => {
              setFromDate(e.target.value);
              if (e.target.value) setMonth('');
            }}
            className="px-2.5 py-2 rounded-xl bg-slate-900 border border-slate-800 text-sm text-slate-200 focus:outline-none focus:border-emerald-500"
          />
          <input
            type="date"
            aria-label="To date"
            value={toDate}
            onChange={(e) => {
              setToDate(e.target.value);
              if (e.target.value) setMonth('');
            }}
            className="px-2.5 py-2 rounded-xl bg-slate-900 border border-slate-800 text-sm text-slate-200 focus:outline-none focus:border-emerald-500"
          />
          <select
            value={paymentMethod}
            onChange={(e) => setPaymentMethod(e.target.value)}
            className="px-2.5 py-2 rounded-xl bg-slate-900 border border-slate-800 text-sm text-slate-200 focus:outline-none focus:border-emerald-500"
          >
            <option value="">{tr('所有付款方式', 'All Payments', 'すべての支払方法')}</option>
            {paymentMethods.map((pm) => (
              <option key={pm} value={pm}>
                {pm}
              </option>
            ))}
          </select>
          <select
            value={reconciled}
            onChange={(e) => setReconciled(e.target.value)}
            className="px-2.5 py-2 rounded-xl bg-slate-900 border border-slate-800 text-sm text-slate-200 focus:outline-none focus:border-emerald-500"
          >
            <option value="">{tr('所有對數狀態', 'All Statuses', 'すべての照合状態')}</option>
            <option value="true">{tr('已對數', 'Reconciled', '照合済')}</option>
            <option value="false">{tr('未對數', 'Unreconciled', '未照合')}</option>
          </select>
          <select
            value={sort}
            onChange={(e) => setSort(e.target.value)}
            className="px-2.5 py-2 rounded-xl bg-slate-900 border border-slate-800 text-sm text-slate-200 focus:outline-none focus:border-emerald-500"
          >
            <option value="date_desc">{tr('日期：新 → 舊', 'Date: Newest', '日付：新しい順')}</option>
            <option value="date_asc">{tr('日期：舊 → 新', 'Date: Oldest', '日付：古い順')}</option>
            <option value="amount_desc">{tr('金額：高 → 低', 'Amount: High → Low', '金額：高い順')}</option>
            <option value="amount_asc">{tr('金額：低 → 高', 'Amount: Low → High', '金額：低い順')}</option>
          </select>
        </div>

        {commonTags.length > 0 && (
          <div className="flex flex-wrap items-center gap-1.5">
            {commonTags.map((ct) => {
              const active = tag.trim().toLowerCase() === ct.toLowerCase();
              return (
                <button
                  key={ct}
                  type="button"
                  onClick={() => setTag(active ? '' : ct)}
                  className={`px-2 py-0.5 rounded-full text-[11px] border transition ${
                    active
                      ? 'bg-sky-500/20 border-sky-400 text-sky-300'
                      : 'bg-slate-900 border-slate-800 text-slate-400 hover:border-slate-700'
                  }`}
                >
                  #{ct}
                </button>
              );
            })}
          </div>
        )}
      </div>

      {/* Bulk Action Bar */}
      {selectMode && (
        <div className="p-3 rounded-2xl bg-slate-900 border border-emerald-500/40 flex flex-wrap items-center gap-2 text-xs">
          <span className="font-semibold text-emerald-300">
            {tr(`已選 ${selectedIds.length} 筆`, `${selectedIds.length} selected`, `${selectedIds.length} 件選択`)}
          </span>
          <button
            type="button"
            onClick={() =>
              setSelectedIds(selectedIds.length === txs.length ? [] : txs.map((x) => x.id))
            }
            className="px-2 py-1 rounded-lg bg-slate-800 text-slate-300 hover:text-white"
          >
            {selectedIds.length === txs.length ? tr('取消全選', 'Clear', '解除') : tr('全選', 'Select All', '全選択')}
          </button>
          <div className="flex items-center gap-1">
            <select
              value={bulkCatId}
              onChange={(e) => setBulkCatId(e.target.value)}
              className="px-2 py-1 rounded-xl bg-slate-950 border border-slate-700 text-xs text-slate-200"
            >
              <option value="">{tr('批次改分類...', 'Set category...', 'カテゴリ変更...')}</option>
              {categories.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.icon} {c.name}
                </option>
              ))}
            </select>
            <button
              type="button"
              disabled={bulkBusy || selectedIds.length === 0 || !bulkCatId}
              onClick={async () => {
                setBulkBusy(true);
                try {
                  await api.bulkTransactions({ ids: selectedIds, action: 'set_category', category_id: bulkCatId });
                  setSelectedIds([]);
                  onRefresh?.();
                } finally {
                  setBulkBusy(false);
                }
              }}
              className="px-2.5 py-1 rounded-xl bg-emerald-500 text-slate-950 font-semibold disabled:opacity-40"
            >
              {tr('套用', 'Apply', '適用')}
            </button>
          </div>
          <div className="flex items-center gap-1">
            <input
              type="text"
              placeholder={tr('批次加 #tag', 'Add #tag', 'タグ追加')}
              value={bulkTag}
              onChange={(e) => setBulkTag(e.target.value)}
              className="w-28 px-2 py-1 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
            />
            <button
              type="button"
              disabled={bulkBusy || selectedIds.length === 0 || !bulkTag.trim()}
              onClick={async () => {
                setBulkBusy(true);
                try {
                  await api.bulkTransactions({ ids: selectedIds, action: 'add_tag', tag: bulkTag.trim() });
                  setBulkTag('');
                  setSelectedIds([]);
                  onRefresh?.();
                } finally {
                  setBulkBusy(false);
                }
              }}
              className="px-2.5 py-1 rounded-xl bg-sky-500/20 border border-sky-500/40 text-sky-300 font-semibold disabled:opacity-40"
            >
              {tr('加標籤', 'Tag', '追加')}
            </button>
          </div>
          <button
            type="button"
            disabled={bulkBusy || selectedIds.length === 0}
            onClick={async () => {
              if (!confirm(tr(`確定刪除已選嘅 ${selectedIds.length} 筆交易？`, `Delete ${selectedIds.length} selected transactions?`, `選択した ${selectedIds.length} 件を削除しますか？`))) return;
              setBulkBusy(true);
              try {
                await api.bulkTransactions({ ids: selectedIds, action: 'delete' });
                setSelectedIds([]);
                onRefresh?.();
              } finally {
                setBulkBusy(false);
              }
            }}
            className="ml-auto inline-flex items-center gap-1 px-2.5 py-1 rounded-xl bg-red-500/15 text-red-300 border border-red-500/30 hover:bg-red-500/25 disabled:opacity-40"
          >
            <Trash2 className="w-3.5 h-3.5" />
            {tr('刪除', 'Delete', '削除')}
          </button>
        </div>
      )}

      {/* Filtered Summary Bar */}
      {!loading && (txs.length > 0 || hasFilters) && (
        <div className="flex flex-wrap items-center justify-between gap-2 px-3.5 py-2 rounded-xl bg-slate-900/80 border border-slate-800 text-xs">
          <div className="flex flex-wrap items-center gap-3 text-slate-300 tabular-nums">
            <span>
              {serverSummary && totalCount > txs.length
                ? tr(`顯示 ${txs.length} / 共 ${totalCount} 筆`, `Showing ${txs.length} of ${totalCount}`, `${totalCount} 件中 ${txs.length} 件表示`)
                : tr(`共 ${totalCount} 筆`, `${totalCount} transactions`, `${totalCount} 件`)}
            </span>
            <span className="text-white font-semibold">
              {tr('淨支出', 'Net Spend', '純支出')}: {formatMoney(netSpend, displayCurrency)}
            </span>
            {incomeTotal > 0 && (
              <span className="text-emerald-300">
                {t('tx.type.income')}: +{formatMoney(incomeTotal, displayCurrency)}
              </span>
            )}
          </div>
          {hasFilters && (
            <button
              type="button"
              onClick={clearFilters}
              className="inline-flex items-center gap-1 px-2 py-0.5 rounded-lg bg-slate-800 text-slate-300 hover:text-emerald-300 transition"
            >
              <RotateCcw className="w-3 h-3" />
              {t('tx.clearFilters')}
            </button>
          )}
        </div>
      )}

      {/* List grouped by date */}
      {loading ? (
        <div className="p-8 text-center text-sm text-slate-500 rounded-2xl bg-slate-900 border border-slate-800">
          {tr('載入中...', 'Loading...', '読み込み中...')}
        </div>
      ) : txs.length === 0 ? (
        <div className="p-8 text-center text-sm text-slate-500 rounded-2xl bg-slate-900 border border-slate-800">
          {tr('暫無符合條件嘅交易紀錄', 'No matching transactions found', '条件に一致する取引はありません')}
        </div>
      ) : (
        <div className="space-y-3">
          {groupedByDate.map((group) => (
            <div
              key={group.dateKey}
              className="rounded-2xl bg-slate-900 border border-slate-800 overflow-hidden"
            >
              <div className="px-3.5 py-2 bg-slate-950/60 border-b border-slate-800/80 flex items-center justify-between text-xs">
                <span className="font-medium text-slate-300">{group.label}</span>
                <span className="text-slate-400 tabular-nums">
                  {tr(`${group.items.length} 筆`, `${group.items.length} items`, `${group.items.length} 件`)}
                  {group.dayNetSpend !== 0 && (
                    <span className="ml-2 text-slate-300 font-medium">
                      {formatMoney(group.dayNetSpend, displayCurrency)}
                    </span>
                  )}
                </span>
              </div>
              <div className="divide-y divide-slate-800/80">
                {group.items.map((tx) => {
                  const meta = getTxTypeMeta(tx.tx_type, t);
                  const checked = selectedIds.includes(tx.id);
                  return (
                    <button
                      key={tx.id}
                      onClick={() => {
                        if (selectMode) {
                          setSelectedIds((prev) =>
                            checked ? prev.filter((id) => id !== tx.id) : [...prev, tx.id],
                          );
                        } else {
                          onEditTx(tx);
                        }
                      }}
                      className={`w-full p-3.5 flex items-center justify-between text-left transition ${
                        checked ? 'bg-emerald-500/10' : 'hover:bg-slate-800/40'
                      }`}
                    >
                      <div className="flex items-center gap-3 min-w-0">
                        {selectMode && (
                          <span className={checked ? 'text-emerald-400' : 'text-slate-500'}>
                            {checked ? <CheckSquare className="w-4 h-4" /> : <Square className="w-4 h-4" />}
                          </span>
                        )}
                        <div className="w-10 h-10 rounded-xl bg-slate-800 flex items-center justify-center text-lg shrink-0">
                          {tx.category_icon || '📦'}
                        </div>
                        <div className="min-w-0">
                          <div className="flex items-center gap-1.5 text-sm font-semibold text-white truncate">
                            <span className="truncate">{tx.merchant || tx.category_name || tr('未命名', 'Untitled', '無題')}</span>
                            {tx.branch && (
                              <span className="px-1.5 py-0.5 rounded bg-slate-800 text-[10px] font-normal text-slate-300 truncate max-w-32 shrink-0">
                                {tx.branch}
                              </span>
                            )}
                            {tx.tx_type && tx.tx_type !== 'expense' && (
                              <span className={`px-1.5 py-0.5 rounded text-[10px] font-medium ${meta.badgeClass}`}>
                                {meta.label}
                              </span>
                            )}
                          </div>
                          <div className="text-xs text-slate-400 flex flex-wrap items-center gap-x-2 gap-y-0.5 mt-0.5">
                            <span>
                              {new Date(tx.occurred_at).toLocaleTimeString(undefined, {
                                hour: '2-digit',
                                minute: '2-digit',
                              })}
                            </span>
                            {tx.category_name && <span>· {tx.category_name}</span>}
                            {tx.payment_method && <span>· {tx.payment_method}</span>}
                            <span className="px-1.5 py-0.5 rounded bg-slate-800 text-[10px] uppercase text-slate-300">
                              {tx.source}
                            </span>
                            {tx.is_reconciled && (
                              <span className="inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded bg-sky-500/15 text-[10px] text-sky-300">
                                <CheckCircle2 className="w-2.5 h-2.5" /> {tr('已對數', 'Reconciled', '照合済')}
                              </span>
                            )}
                            {(tx.tags || []).map((tg) => (
                              <span
                                key={tg}
                                onClick={(e) => {
                                  e.stopPropagation();
                                  setTag(tg);
                                }}
                                className="px-1.5 py-0.5 rounded bg-purple-500/15 text-[10px] text-purple-300 hover:bg-purple-500/25"
                              >
                                #{tg}
                              </span>
                            ))}
                            {tx.note && <span className="text-slate-500 truncate max-w-44">({tx.note})</span>}
                          </div>
                        </div>
                      </div>
                      <div className={`text-base font-bold tabular-nums pl-3 ${meta.amountClass}`}>
                        {meta.prefix}
                        {formatMoney(tx.amount, tx.currency)}
                      </div>
                    </button>
                  );
                })}
              </div>
            </div>
          ))}
          {hasMore && (
            <div className="flex justify-center pt-1">
              <button
                type="button"
                disabled={loadingMore}
                onClick={loadMore}
                className="px-4 py-2 rounded-xl bg-slate-900 border border-slate-700 hover:border-emerald-500/50 text-xs font-medium text-slate-200 hover:text-emerald-300 disabled:opacity-50 transition"
              >
                {loadingMore
                  ? tr('載入中...', 'Loading...', '読み込み中...')
                  : tr('載入更多交易紀錄', 'Load More Transactions', 'さらに読み込む')}
              </button>
            </div>
          )}
        </div>
      )}
    </div>
  );
};
