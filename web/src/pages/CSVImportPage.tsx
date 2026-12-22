import React, { useEffect, useState } from 'react';
import { ArrowLeft, CheckCircle2, ChevronDown, FileSpreadsheet, Sparkles, Upload } from 'lucide-react';
import { api } from '../api/client';
import { useI18n } from '../i18n';
import type { CSVActionType, CSVPreviewResponse, CSVProfile, Category, TxType } from '../types';
import { formatMoney } from './DashboardPage';

interface CSVImportPageProps {
  categories: Category[];
  onRefreshAll: () => void;
  onBack?: () => void;
}

export const CSVImportPage: React.FC<CSVImportPageProps> = ({ categories, onRefreshAll, onBack }) => {
  const { t, tr } = useI18n();
  const [profiles, setProfiles] = useState<CSVProfile[]>([]);
  const [profileId, setProfileId] = useState('auto');
  const [file, setFile] = useState<File | null>(null);
  const [csvText, setCsvText] = useState('');
  const [useAI, setUseAI] = useState(true);
  const [preview, setPreview] = useState<CSVPreviewResponse | null>(null);
  const [actions, setActions] = useState<Record<number, CSVActionType>>({});
  const [rowCats, setRowCats] = useState<Record<number, string>>({});
  const [rowTxTypes, setRowTxTypes] = useState<Record<number, TxType>>({});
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
      const initTypes: Record<number, TxType> = {};
      res.rows.forEach((r) => {
        initActions[r.row_number] = r.suggested_action;
        initCats[r.row_number] = r.category_id;
        initTypes[r.row_number] = r.tx_type || 'expense';
      });
      setActions(initActions);
      setRowCats(initCats);
      setRowTxTypes(initTypes);
    } catch (err) {
      setError(err instanceof Error ? err.message : tr('解析失敗', 'Parse failed', '解析に失敗しました'));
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
          branch: r.branch || '',
          tx_type: rowTxTypes[r.row_number] || r.tx_type || 'expense',
          amount: r.amount,
          currency: r.currency,
          payment_method: r.payment_method,
          category_id: rowCats[r.row_number] || r.category_id,
          tags: r.tags || [],
          matched_transaction_id: r.matched_transaction?.id,
          raw_line: r.raw_line,
        })),
      });
      setMsg(
        tr(
          `✅ 匯入完成：新增 ${res.imported_count} 筆、對數 ${res.reconciled_count} 筆、略過 ${res.skipped_count} 筆`,
          `✅ Import complete: ${res.imported_count} imported, ${res.reconciled_count} reconciled, ${res.skipped_count} skipped`,
          `✅ インポート完了：新規 ${res.imported_count} 件、照合 ${res.reconciled_count} 件、スキップ ${res.skipped_count} 件`,
        ),
      );
      setPreview(null);
      setFile(null);
      setCsvText('');
      onRefreshAll();
    } catch (err) {
      setError(err instanceof Error ? err.message : tr('匯入失敗', 'Import failed', 'インポートに失敗しました'));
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
          {tr(
            '直接上傳任何銀行 / 信用卡 CSV（自動識別日期 / 商戶 / 金額欄位及編碼），自動對數並用 AI 分類',
            'Upload any bank or card CSV — columns (date, merchant, amount) and encoding are auto-detected, reconciled, and categorized with AI.',
            '銀行・クレジットカードのCSVをそのままアップロード（日付・店舗・金額列と文字コードを自動検出し、照合・AI分類します）',
          )}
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
          <label className="block text-xs text-slate-400 mb-1.5">
            {tr('上傳 CSV 檔案（自動識別欄位，唔使揀銀行格式）', 'Upload CSV file (auto-detects columns, no bank template needed)', 'CSVファイルをアップロード（列を自動検出）')}
          </label>
          <label className="flex items-center justify-center gap-2 px-4 py-4 rounded-xl bg-slate-950 border border-dashed border-slate-700 hover:border-emerald-500 text-sm text-slate-300 cursor-pointer transition">
            <Upload className="w-4 h-4 text-emerald-400" />
            <span className="truncate">{file ? file.name : tr('點擊揀選 .csv 檔案', 'Click to select a .csv file', '.csv ファイルを選択')}</span>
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
            <label className="block text-xs text-slate-400 mb-1">
              {tr('或者直接貼上 CSV 內容', 'Or paste raw CSV text', 'またはCSVテキストを直接貼り付け')}
            </label>
            <textarea
              rows={3}
              placeholder="Date,Merchant,Amount&#10;2026-12-01,Coffee Shop,45.00"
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
            {tr('用 AI 批次自動分類未知商戶（無命中商戶規則時）', 'Auto-categorize unknown merchants with AI', '未知の店舗をAIで一括自動分類')}
          </label>
          <div className="flex gap-2">
            {file && (
              <button
                type="button"
                onClick={() => setFile(null)}
                className="px-3 py-2 rounded-xl bg-slate-800 text-xs text-slate-300"
              >
                {tr('清除檔案', 'Clear File', 'クリア')}
              </button>
            )}
            <button
              type="button"
              disabled={loading || (!file && !csvText.trim())}
              onClick={handlePreview}
              className="flex items-center gap-1.5 px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400 disabled:opacity-50"
            >
              <Sparkles className="w-4 h-4" />
              {loading
                ? tr('自動識別及分析中...', 'Detecting & analyzing...', '自動検出・解析中...')
                : tr('自動識別並預覽對數', 'Auto-Detect & Preview', '自動検出してプレビュー')}
            </button>
          </div>
        </div>

        {profiles.length > 0 && (
          <details className="group pt-2 border-t border-slate-800/80">
            <summary className="cursor-pointer list-none flex items-center justify-between text-[11px] text-slate-400 hover:text-slate-200">
              <span>
                {tr('進階：手動指定已儲存欄位範本（目前：', 'Advanced: Override with saved CSV template (current: ', '詳細：保存済みテンプレートを指定（現在: ')}
                {profileId === 'auto'
                  ? tr('✨ 自動識別', '✨ Auto-Detect', '✨ 自動検出')
                  : profiles.find((p) => p.id === profileId)?.name || profileId}
                {tr('）', ')', '）')}
              </span>
              <ChevronDown className="w-3.5 h-3.5 transition-transform group-open:rotate-180" />
            </summary>
            <div className="mt-2">
              <select
                value={profileId}
                onChange={(e) => setProfileId(e.target.value)}
                className="w-full sm:w-80 px-3 py-1.5 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
              >
                <option value="auto">{tr('✨ 自動識別欄位（預設推薦）', '✨ Auto-Detect Columns (Recommended)', '✨ 列を自動検出（推奨）')}</option>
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
            {tr('已自動對應欄位', 'Auto-mapped columns', '列を自動マッピング')}
            {preview.used_llm_detect ? tr(' (AI 輔助)', ' (AI assisted)', ' (AI補助)') : ''}：
          </span>
          <span>{tr('日期', 'Date', '日付')} <code className="text-white">{preview.detected_profile.date_column}</code></span>
          <span>{tr('商戶', 'Merchant', '店舗')} <code className="text-white">{preview.detected_profile.merchant_column}</code></span>
          <span>{tr('金額', 'Amount', '金額')} <code className="text-white">{preview.detected_profile.amount_column}</code></span>
          <span>{tr('編碼', 'Encoding', '文字コード')} <code className="text-white">{preview.detected_encoding}</code></span>
        </div>
      )}

      {/* Preview Results */}
      {preview && (
        <div className="space-y-3">
          <div className="grid grid-cols-2 sm:grid-cols-4 gap-2.5">
            <div className="p-3 rounded-xl bg-slate-900 border border-slate-800">
              <div className="text-xs text-slate-400">{tr('新交易 (New)', 'New', '新規')}</div>
              <div className="text-xl font-bold text-emerald-400">{preview.summary.new}</div>
            </div>
            <div className="p-3 rounded-xl bg-slate-900 border border-slate-800">
              <div className="text-xs text-slate-400">{tr('自動對數 (Reconciled)', 'Reconciled', '照合済')}</div>
              <div className="text-xl font-bold text-sky-400">{preview.summary.reconciled}</div>
            </div>
            <div className="p-3 rounded-xl bg-slate-900 border border-slate-800">
              <div className="text-xs text-slate-400">{tr('疑似重覆', 'Possible Duplicate', '重複候補')}</div>
              <div className="text-xl font-bold text-amber-400">
                {preview.summary.possible_duplicate}
              </div>
            </div>
            <div className="p-3 rounded-xl bg-slate-900 border border-slate-800">
              <div className="text-xs text-slate-400">{tr('已略過 (非消費)', 'Skipped', 'スキップ')}</div>
              <div className="text-xl font-bold text-slate-400">{preview.summary.skipped}</div>
            </div>
          </div>

          <div className="text-xs text-slate-400 flex flex-wrap items-center gap-2">
            <span>
              {tr('偵測編碼', 'Encoding', '文字コード')}: <span className="text-slate-200 font-mono">{preview.detected_encoding}</span> · {tr('格式', 'Profile', 'テンプレート')}:{' '}
              {preview.profile_name}
            </span>
            {preview.ai_categorized_count > 0 && (
              <span className="px-2 py-0.5 rounded-full bg-emerald-500/15 text-emerald-300 border border-emerald-500/30">
                {tr(
                  `✨ AI 自動分類了 ${preview.ai_categorized_count} 筆未知商戶`,
                  `✨ AI categorized ${preview.ai_categorized_count} unknown merchants`,
                  `✨ AI が ${preview.ai_categorized_count} 件の未知店舗を分類しました`,
                )}
              </span>
            )}
          </div>

          {preview.ai_categorize_error && (
            <div className="p-3 rounded-xl bg-amber-500/15 border border-amber-500/30 text-amber-200 text-xs break-all">
              {tr('⚠️ AI 自動分類遇到錯誤（未能分類項目已暫設為預設分類）：', '⚠️ AI auto-categorization error (unclassified rows kept default category): ', '⚠️ AI自動分類でエラーが発生しました: ')}
              {preview.ai_categorize_error}
            </div>
          )}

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
                            ? tr('新交易', 'New', '新規')
                            : r.status === 'reconciled'
                              ? tr('已對數', 'Reconciled', '照合済')
                              : r.status === 'possible_duplicate'
                                ? tr('疑似重覆', 'Duplicate?', '重複候補')
                                : tr('已略過', 'Skipped', 'スキップ')}
                        </span>
                        <span className="text-sm font-semibold text-white truncate">
                          {r.merchant || tr('(無商戶名)', '(No merchant)', '(店舗名なし)')}
                        </span>
                        {r.branch && (
                          <span className="px-1.5 py-0.5 rounded bg-slate-800 text-[10px] font-normal text-slate-300 truncate max-w-32 shrink-0">
                            {r.branch}
                          </span>
                        )}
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
                        {r.amount > 0 && <option value="import_new">{tr('匯入新數', 'Import New', '新規取込')}</option>}
                        {r.matched_transaction && <option value="reconcile">{tr('合併對數', 'Reconcile', '照合マージ')}</option>}
                        <option value="skip">{tr('略過', 'Skip', 'スキップ')}</option>
                      </select>
                    </div>
                  </div>

                  {act === 'import_new' && (
                    <div className="flex flex-wrap items-center gap-2 text-xs">
                      <span className="text-slate-400">{tr('類型：', 'Type:', '種別:')}</span>
                      <select
                        value={rowTxTypes[r.row_number] || r.tx_type || 'expense'}
                        onChange={(e) =>
                          setRowTxTypes({ ...rowTxTypes, [r.row_number]: e.target.value as TxType })
                        }
                        className="px-2.5 py-1.5 rounded-xl bg-slate-950 border border-slate-700 text-xs text-slate-200"
                      >
                        <option value="expense">{t('tx.type.expense')}</option>
                        <option value="refund">{t('tx.type.refund')}</option>
                        <option value="income">{t('tx.type.income')}</option>
                        <option value="transfer">{t('tx.type.transfer')}</option>
                      </select>
                      <span className="text-slate-400 ml-1">{tr('分類：', 'Category:', 'カテゴリ:')}</span>
                      <select
                        value={rowCats[r.row_number] || r.category_id}
                        onChange={(e) =>
                          setRowCats({ ...rowCats, [r.row_number]: e.target.value })
                        }
                        className="px-2.5 py-1.5 rounded-xl bg-slate-950 border border-slate-700 text-xs text-slate-200"
                      >
                        {categories.map((c) => (
                          <option key={c.id} value={c.id}>
                            {c.icon} {c.name}
                          </option>
                        ))}
                      </select>
                      {(r.tags || []).map((tg) => (
                        <span key={tg} className="px-1.5 py-0.5 rounded bg-purple-500/15 text-[10px] text-purple-300">
                          #{tg}
                        </span>
                      ))}
                    </div>
                  )}

                  {r.matched_transaction && (
                    <div className="p-2 rounded-xl bg-slate-950 border border-slate-800 text-xs text-sky-300">
                      {tr('匹配現有交易：', 'Matched existing: ', '既存取引と一致: ')}
                      {r.matched_transaction.merchant} ·{' '}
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
              {committing ? tr('處理中...', 'Importing...', '処理中...') : tr('確認匯入及對數', 'Confirm Import & Reconcile', 'インポート・照合を確定')}
            </button>
          </div>
        </div>
      )}
    </div>
  );
};
