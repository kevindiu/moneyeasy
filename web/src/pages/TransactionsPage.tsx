import React, { useEffect, useState } from 'react';
import { CheckCircle2, Download, Search } from 'lucide-react';
import { api } from '../api/client';
import { useI18n } from '../i18n';
import type { Category, Transaction, TxType } from '../types';
import { formatMoney, getTxTypeMeta } from './DashboardPage';

interface TransactionsPageProps {
  refreshKey: number;
  categories: Category[];
  defaultCurrency?: string;
  onEditTx: (tx: Transaction) => void;
}

export const TransactionsPage: React.FC<TransactionsPageProps> = ({
  refreshKey,
  categories,
  defaultCurrency = 'USD',
  onEditTx,
}) => {
  const { t } = useI18n();
  const [txs, setTxs] = useState<Transaction[]>([]);
  const [loading, setLoading] = useState(true);
  const [query, setQuery] = useState('');
  const [tag, setTag] = useState('');
  const [month, setMonth] = useState('');
  const [categoryId, setCategoryId] = useState('');
  const [source, setSource] = useState('');
  const [txType, setTxType] = useState<'' | TxType>('');

  useEffect(() => {
    let active = true;
    setLoading(true);
    api
      .listTransactions({ month, category_id: categoryId, source, tx_type: txType, tag, q: query })
      .then((res) => {
        if (active) setTxs(res);
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [month, categoryId, source, txType, tag, query, refreshKey]);

  const netSpend = txs.reduce((sum, t) => {
    if (t.tx_type === 'income' || t.tx_type === 'transfer') return sum;
    return t.tx_type === 'refund' ? sum - t.amount : sum + t.amount;
  }, 0);
  const incomeTotal = txs.reduce((sum, t) => (t.tx_type === 'income' ? sum + t.amount : sum), 0);
  const displayCurrency = txs[0]?.currency || defaultCurrency || 'USD';

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-xl font-bold text-white">{t('tx.title')}</h1>
        <div className="flex items-center gap-3">
          <span className="text-xs text-slate-400">
            {txs.length} 筆 · 淨支出 {formatMoney(netSpend, displayCurrency)}
            {incomeTotal > 0 ? ` · 收入 ${formatMoney(incomeTotal, displayCurrency)}` : ''}
          </span>
          <button
            type="button"
            onClick={() =>
              api.downloadTransactionsCSV({ month, category_id: categoryId, source, tx_type: txType, tag, q: query })
            }
            className="flex items-center gap-1 px-2.5 py-1.5 rounded-xl bg-slate-800 hover:bg-slate-700 text-xs font-medium text-emerald-300 border border-slate-700"
          >
            <Download className="w-3.5 h-3.5" /> {t('tx.exportCsv')}
          </button>
        </div>
      </div>

      {/* Filters */}
      <div className="grid grid-cols-1 sm:grid-cols-6 gap-2">
        <div className="relative sm:col-span-2">
          <Search className="w-4 h-4 text-slate-500 absolute left-3 top-1/2 -translate-y-1/2" />
          <input
            type="text"
            placeholder={t('tx.searchPlaceholder')}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            className="w-full pl-9 pr-3 py-2 rounded-xl bg-slate-900 border border-slate-800 text-sm text-white focus:outline-none focus:border-emerald-500"
          />
        </div>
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
          <option value="">全部分類</option>
          {categories.map((c) => (
            <option key={c.id} value={c.id}>
              {c.icon} {c.name}
            </option>
          ))}
        </select>
        <div className="flex gap-2">
          <input
            type="month"
            value={month}
            onChange={(e) => setMonth(e.target.value)}
            className="flex-1 px-2.5 py-2 rounded-xl bg-slate-900 border border-slate-800 text-sm text-slate-200 focus:outline-none focus:border-emerald-500"
          />
          <select
            value={source}
            onChange={(e) => setSource(e.target.value)}
            className="px-2.5 py-2 rounded-xl bg-slate-900 border border-slate-800 text-sm text-slate-200 focus:outline-none focus:border-emerald-500"
          >
            <option value="">全部來源</option>
            <option value="manual">Manual</option>
            <option value="push">Push</option>
            <option value="email">Email</option>
            <option value="csv">CSV</option>
          </select>
        </div>
        <select
          value={txType}
          onChange={(e) => setTxType(e.target.value as '' | TxType)}
          className="px-3 py-2 rounded-xl bg-slate-900 border border-slate-800 text-sm text-slate-200 focus:outline-none focus:border-emerald-500"
        >
          <option value="">全部類型</option>
          <option value="expense">支出</option>
          <option value="income">收入</option>
          <option value="refund">退款</option>
          <option value="transfer">轉帳</option>
        </select>
      </div>

      {/* List */}
      <div className="rounded-2xl bg-slate-900 border border-slate-800 divide-y divide-slate-800/80">
        {loading ? (
          <div className="p-8 text-center text-sm text-slate-500">載入中...</div>
        ) : txs.length === 0 ? (
          <div className="p-8 text-center text-sm text-slate-500">暫無符合條件嘅交易紀錄</div>
        ) : (
          txs.map((tx) => {
            const meta = getTxTypeMeta(tx.tx_type);
            return (
              <button
                key={tx.id}
                onClick={() => onEditTx(tx)}
                className="w-full p-3.5 flex items-center justify-between text-left hover:bg-slate-800/40 transition first:rounded-t-2xl last:rounded-b-2xl"
              >
                <div className="flex items-center gap-3 min-w-0">
                  <div className="w-10 h-10 rounded-xl bg-slate-800 flex items-center justify-center text-lg shrink-0">
                    {tx.category_icon || '📦'}
                  </div>
                  <div className="min-w-0">
                    <div className="flex items-center gap-1.5 text-sm font-semibold text-white truncate">
                      <span className="truncate">{tx.merchant || tx.category_name || '未命名'}</span>
                      {tx.tx_type && tx.tx_type !== 'expense' && (
                        <span className={`px-1.5 py-0.5 rounded text-[10px] font-medium ${meta.badgeClass}`}>
                          {meta.label}
                        </span>
                      )}
                    </div>
                    <div className="text-xs text-slate-400 flex flex-wrap items-center gap-x-2 gap-y-0.5 mt-0.5">
                      <span>
                        {new Date(tx.occurred_at).toLocaleString(undefined, {
                          year: 'numeric',
                          month: '2-digit',
                          day: '2-digit',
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
                          <CheckCircle2 className="w-2.5 h-2.5" /> 已對數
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
          })
        )}
      </div>
    </div>
  );
};
