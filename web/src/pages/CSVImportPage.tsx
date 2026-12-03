import React, { useEffect, useState } from 'react';
import { ArrowLeft, CheckCircle2, ChevronDown, FileSpreadsheet, Sparkles, Upload } from 'lucide-react';
import { api } from '../api/client';
import { useI18n } from '../i18n';
import type { CSVActionType, CSVPreviewResponse, CSVProfile, Category } from '../types';
import { formatMoney } from './DashboardPage';

interface CSVImportPageProps {
  categories: Category[];
  onRefreshAll: () => void;
  onBack?: () => void;
}

export const CSVImportPage: React.FC<CSVImportPageProps> = ({ categories, onRefreshAll, onBack }) => {
  const { t } = useI18n();
  const [profiles, setProfiles] = useState<CSVProfile[]>([]);
  const [profileId, setProfileId] = useState('auto');
  const [file, setFile] = useState<File | null>(null);
  const [csvText, setCsvText] = useState('');
  const [useAI, setUseAI] = useState(true);
  const [preview, setPreview] = useState<CSVPreviewResponse | null>(null);
  const [actions, setActions] = useState<Record<number, CSVActionType>>({});
  const [rowCats, setRowCats] = useState<Record<number, string>>({});
  const [loading, setLoading] = useState(false);
  const [committing, setCommitting] = useState(false);
  const [msg, setMsg] = useState('');
  const [error, setError] = useState('');

  useEffect(() => {
    api.listCSVProfiles().then((list) => {
      setProfiles(list);
    });
  }, []);

  const handlePreview = async () => {
    setLoading(true);
    setError('');
    setMsg('');
    try {
      const targetProfile = profileId || 'auto';
      const res = file
        ? await api.previewCSVFile(targetProfile, file, useAI)
        : await api.previewCSVText(targetProfile, csvText, useAI);
      setPreview(res);
      const initActions: Record<number, CSVActionType> = {};
      const initCats: Record<number, string> = {};
      res.rows.forEach((r) => {
        initActions[r.row_number] = r.suggested_action;
        initCats[r.row_number] = r.category_id;
      });
      setActions(initActions);
      setRowCats(initCats);
    } catch (err) {
      setError(err instanceof Error ? err.message : '解析失敗');
    } finally {
      setLoading(false);
    }
  };

  const handleCommit = async () => {
    if (!preview) return;
    setCommitting(true);
    setError('');
    try {
      const res = await api.commitCSV({
        profile_id: preview.profile_id,
        rows: preview.rows.map((r) => ({
          row_number: r.row_number,
          action: actions[r.row_number] || r.suggested_action,
          occurred_at: r.occurred_at,
          merchant: r.merchant,
          amount: r.amount,
          currency: r.currency,
          payment_method: r.payment_method,
          category_id: rowCats[r.row_number] || r.category_id,
          matched_transaction_id: r.matched_transaction?.id,
          raw_line: r.raw_line,
        })),
      });
      setMsg(
        `✅ 匯入完成：新增 ${res.imported_count} 筆、對數 ${res.reconciled_count} 筆、略過 ${res.skipped_count} 筆`,
      );
      setPreview(null);
      setFile(null);
      setCsvText('');
      onRefreshAll();
    } catch (err) {
      setError(err instanceof Error ? err.message : '匯入失敗');
    } finally {
      setCommitting(false);
    }
  };

  return (
    <div className="space-y-4">
      <div className="space-y-1">
        {onBack && (
          <button
            type="button"
            onClick={onBack}
            className="inline-flex items-center gap-1 text-xs text-slate-400 hover:text-emerald-300 mb-1"
          >
            <ArrowLeft className="w-3.5 h-3.5" /> {t('csv.backToTx')}
          </button>
        )}
        <h1 className="text-xl font-bold text-white">{t('csv.title')}</h1>
        <p className="text-xs text-slate-400">
          直接上傳任何銀行 / 信用卡 CSV（自動識別日期 / 商戶 / 金額欄位及編碼），自動對數並用 AI 分類
        </p>
      </div>

      {error && (
        <div className="p-3 rounded-xl bg-red-500/15 border border-red-500/30 text-red-300 text-sm">
          {error}
        </div>
      )}
      {msg && (
        <div className="p-3 rounded-xl bg-emerald-500/15 border border-emerald-500/30 text-emerald-300 text-sm flex items-center gap-2">
          <CheckCircle2 className="w-4 h-4 shrink-0" />
          <span>{msg}</span>
        </div>
      )}

      {/* Upload (Zero-Config Auto-Detect by Default) */}
      <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
        <div>
          <label className="block text-xs text-slate-400 mb-1.5">上傳 CSV 檔案（自動識別欄位，唔使揀銀行格式）</label>
          <label className="flex items-center justify-center gap-2 px-4 py-4 rounded-xl bg-slate-950 border border-dashed border-slate-700 hover:border-emerald-500 text-sm text-slate-300 cursor-pointer transition">
            <Upload className="w-4 h-4 text-emerald-400" />
            <span className="truncate">{file ? file.name : '點擊揀選 .csv 檔案'}</span>
            <input
              type="file"
              accept=".csv,text/csv"
              onChange={(e) => setFile(e.target.files?.[0] || null)}
              className="hidden"
            />
          </label>
        </div>

        {!file && (
          <div>
            <label className="block text-xs text-slate-400 mb-1">或者直接貼上 CSV 內容</label>
            <textarea
              rows={3}
              placeholder="Date,Merchant,Amount&#10;2026-12-01,Starbucks,45.00"
              value={csvText}
              onChange={(e) => setCsvText(e.target.value)}
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs font-mono text-white"
            />
          </div>
        )}

        <div className="flex flex-wrap items-center justify-between gap-2">
          <label className="flex items-center gap-2 text-xs text-slate-300 cursor-pointer">
            <input
              type="checkbox"
              checked={useAI}
              onChange={(e) => setUseAI(e.target.checked)}
            />
            用 AI 批次自動分類未知商戶（無命中商戶規則時）
          </label>
          <div className="flex gap-2">
            {file && (
              <button
                type="button"
                onClick={() => setFile(null)}
                className="px-3 py-2 rounded-xl bg-slate-800 text-xs text-slate-300"
              >
                清除檔案
              </button>
            )}
            <button
              type="button"
              disabled={loading || (!file && !csvText.trim())}
              onClick={handlePreview}
              className="flex items-center gap-1.5 px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400 disabled:opacity-50"
            >
              <Sparkles className="w-4 h-4" />
              {loading ? '自動識別及分析中...' : '自動識別並預覽對數'}
            </button>
          </div>
        </div>

        {profiles.length > 0 && (
          <details className="group pt-2 border-t border-slate-800/80">
            <summary className="cursor-pointer list-none flex items-center justify-between text-[11px] text-slate-400 hover:text-slate-200">
              <span>進階：手動指定已儲存欄位範本（目前：{profileId === 'auto' ? '✨ 自動識別' : profiles.find((p) => p.id === profileId)?.name || profileId}）</span>
              <ChevronDown className="w-3.5 h-3.5 transition-transform group-open:rotate-180" />
            </summary>
            <div className="mt-2">
              <select
                value={profileId}
                onChange={(e) => setProfileId(e.target.value)}
                className="w-full sm:w-80 px-3 py-1.5 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
              >
                <option value="auto">✨ 自動識別欄位（預設推薦）</option>
                {profiles.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name} ({p.payment_method || p.currency})
                  </option>
                ))}
              </select>
            </div>
          </details>
        )}
      </div>

      {preview?.detected_profile && (
        <div className="p-3 rounded-xl bg-sky-500/10 border border-sky-500/30 text-xs text-sky-200 flex flex-wrap items-center gap-x-4 gap-y-1">
          <span className="font-semibold flex items-center gap-1">
            <FileSpreadsheet className="w-3.5 h-3.5" />
            已自動對應欄位{preview.used_llm_detect ? ' (AI 輔助)' : ''}：
          </span>
          <span>日期 <code className="text-white">{preview.detected_profile.date_column}</code></span>
          <span>商戶 <code className="text-white">{preview.detected_profile.merchant_column}</code></span>
          <span>金額 <code className="text-white">{preview.detected_profile.amount_column}</code></span>
          <span>編碼 <code className="text-white">{preview.detected_encoding}</code></span>
        </div>
      )}

      {/* Preview Results */}
      {preview && (
        <div className="space-y-3">
          <div className="grid grid-cols-2 sm:grid-cols-4 gap-2.5">
            <div className="p-3 rounded-xl bg-slate-900 border border-slate-800">
              <div className="text-xs text-slate-400">新交易 (New)</div>
              <div className="text-xl font-bold text-emerald-400">{preview.summary.new}</div>
            </div>
            <div className="p-3 rounded-xl bg-slate-900 border border-slate-800">
              <div className="text-xs text-slate-400">自動對數 (Reconciled)</div>
              <div className="text-xl font-bold text-sky-400">{preview.summary.reconciled}</div>
            </div>
            <div className="p-3 rounded-xl bg-slate-900 border border-slate-800">
              <div className="text-xs text-slate-400">疑似重覆</div>
              <div className="text-xl font-bold text-amber-400">
                {preview.summary.possible_duplicate}
              </div>
            </div>
            <div className="p-3 rounded-xl bg-slate-900 border border-slate-800">
              <div className="text-xs text-slate-400">已略過 (非消費)</div>
              <div className="text-xl font-bold text-slate-400">{preview.summary.skipped}</div>
            </div>
          </div>

          <div className="text-xs text-slate-400 flex flex-wrap items-center gap-2">
            <span>
              偵測編碼：<span className="text-slate-200 font-mono">{preview.detected_encoding}</span> · 格式：
              {preview.profile_name}
            </span>
            {preview.ai_categorized_count > 0 && (
              <span className="px-2 py-0.5 rounded-full bg-emerald-500/15 text-emerald-300 border border-emerald-500/30">
                ✨ AI 自動分類了 {preview.ai_categorized_count} 筆未知商戶
              </span>
            )}
          </div>

          <div className="rounded-2xl bg-slate-900 border border-slate-800 divide-y divide-slate-800">
            {preview.rows.map((r) => {
              const act = actions[r.row_number] || r.suggested_action;
              return (
                <div key={r.row_number} className="p-3.5 space-y-2">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span className="text-xs text-slate-500">#{r.row_number}</span>
                        <span
                          className={`px-2 py-0.5 rounded-full text-[11px] font-medium ${
                            r.status === 'new'
                              ? 'bg-emerald-500/15 text-emerald-300'
                              : r.status === 'reconciled'
                                ? 'bg-sky-500/15 text-sky-300'
                                : r.status === 'possible_duplicate'
                                  ? 'bg-amber-500/15 text-amber-300'
                                  : 'bg-slate-800 text-slate-400'
                          }`}
                        >
                          {r.status === 'new'
                            ? '新交易'
                            : r.status === 'reconciled'
                              ? '已對數'
                              : r.status === 'possible_duplicate'
                                ? '疑似重覆'
                                : '已略過'}
                        </span>
                        <span className="text-sm font-semibold text-white truncate">
                          {r.merchant || '(無商戶名)'}
                        </span>
                      </div>
                      <div className="text-xs text-slate-400 mt-0.5">
                        {r.date_raw || new Date(r.occurred_at).toLocaleDateString()}
                        {r.skip_reason && <span className="ml-2 text-slate-500">· {r.skip_reason}</span>}
                      </div>
                    </div>

                    <div className="flex items-center gap-2">
                      {r.amount > 0 && (
                        <span className="text-sm font-bold text-white tabular-nums">
                          {formatMoney(r.amount, r.currency)}
                        </span>
                      )}
                      <select
                        value={act}
                        onChange={(e) =>
                          setActions({ ...actions, [r.row_number]: e.target.value as CSVActionType })
                        }
                        className="px-2.5 py-1.5 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
                      >
                        {r.amount > 0 && <option value="import_new">匯入新數</option>}
                        {r.matched_transaction && <option value="reconcile">合併對數</option>}
                        <option value="skip">略過</option>
                      </select>
                    </div>
                  </div>

                  {act === 'import_new' && (
                    <div className="flex items-center gap-2 text-xs">
                      <span className="text-slate-400">分類：</span>
                      <select
                        value={rowCats[r.row_number] || r.category_id}
                        onChange={(e) =>
                          setRowCats({ ...rowCats, [r.row_number]: e.target.value })
                        }
                        className="px-2.5 py-1 rounded-lg bg-slate-950 border border-slate-700 text-xs text-slate-200"
                      >
                        {categories.map((c) => (
                          <option key={c.id} value={c.id}>
                            {c.icon} {c.name}
                          </option>
                        ))}
                      </select>
                    </div>
                  )}

                  {r.matched_transaction && (
                    <div className="p-2 rounded-xl bg-slate-950 border border-slate-800 text-xs text-sky-300">
                      匹配現有交易：{r.matched_transaction.merchant} ·{' '}
                      {formatMoney(r.matched_transaction.amount, r.matched_transaction.currency)} (
                      {r.matched_transaction.source} ·{' '}
                      {new Date(r.matched_transaction.occurred_at).toLocaleDateString()})
                    </div>
                  )}
                </div>
              );
            })}
          </div>

          <div className="flex justify-end">
            <button
              type="button"
              disabled={committing}
              onClick={handleCommit}
              className="px-5 py-2.5 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-sm hover:bg-emerald-400 disabled:opacity-50"
            >
              {committing ? '處理中...' : '確認匯入及對數'}
            </button>
          </div>
        </div>
      )}
    </div>
  );
};
