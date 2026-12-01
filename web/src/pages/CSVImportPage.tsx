import React, { useEffect, useState } from 'react';
import { CheckCircle2, FileSpreadsheet, Sparkles, Upload } from 'lucide-react';
import { api } from '../api/client';
import { useI18n } from '../i18n';
import type { CSVActionType, CSVDetectResult, CSVPreviewResponse, CSVProfile, Category } from '../types';
import { formatMoney } from './DashboardPage';

interface CSVImportPageProps {
  categories: Category[];
  onRefreshAll: () => void;
}

export const CSVImportPage: React.FC<CSVImportPageProps> = ({ categories, onRefreshAll }) => {
  const { t } = useI18n();
  const [profiles, setProfiles] = useState<CSVProfile[]>([]);
  const [profileId, setProfileId] = useState('');
  const [file, setFile] = useState<File | null>(null);
  const [csvText, setCsvText] = useState('');
  const [useAI, setUseAI] = useState(true);
  const [detected, setDetected] = useState<CSVDetectResult | null>(null);
  const [detectName, setDetectName] = useState('');
  const [detecting, setDetecting] = useState(false);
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
      if (list.length > 0 && !profileId) {
        setProfileId(list[0].id);
      }
    });
  }, [profileId]);

  const handleAutoDetect = async () => {
    if (!file && !csvText.trim()) return;
    setDetecting(true);
    setError('');
    setMsg('');
    try {
      const res = file ? await api.detectCSVFile(file) : await api.detectCSVText(csvText);
      setDetected(res);
      setDetectName(file ? file.name.replace(/\.csv$/i, '') : res.profile.name);
    } catch (err) {
      setError(err instanceof Error ? err.message : '自動偵測失敗');
    } finally {
      setDetecting(false);
    }
  };

  const handleSaveDetectedAndPreview = async () => {
    if (!detected) return;
    setLoading(true);
    setError('');
    try {
      const created = await api.createCSVProfile({
        ...detected.profile,
        name: detectName.trim() || detected.profile.name,
      });
      const updated = await api.listCSVProfiles();
      setProfiles(updated);
      setProfileId(created.id);
      setDetected(null);
      const res = file
        ? await api.previewCSVFile(created.id, file, useAI)
        : await api.previewCSVText(created.id, csvText, useAI);
      setPreview(res);
      const initActions: Record<number, CSVActionType> = {};
      const initCats: Record<number, string> = {};
      res.rows.forEach((r) => {
        initActions[r.row_number] = r.suggested_action;
        initCats[r.row_number] = r.category_id;
      });
      setActions(initActions);
      setRowCats(initCats);
      setMsg(`✨ 已建立新 CSV Profile「${created.name}」並完成預覽`);
    } catch (err) {
      setError(err instanceof Error ? err.message : '儲存失敗');
    } finally {
      setLoading(false);
    }
  };

  const handlePreview = async () => {
    if (!profileId) return;
    setLoading(true);
    setError('');
    setMsg('');
    try {
      const res = file
        ? await api.previewCSVFile(profileId, file, useAI)
        : await api.previewCSVText(profileId, csvText, useAI);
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
      <div>
        <h1 className="text-xl font-bold text-white">{t('csv.title')}</h1>
        <p className="text-xs text-slate-400">
          支援任何銀行 / 信用卡 CSV（自動偵測 UTF-8 / Shift-JIS 編碼），自動核對原有 Push / Email 交易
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

      {/* Upload & Profile Selection */}
      <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div>
            <label className="block text-xs text-slate-400 mb-1">CSV 格式設定 (Profile)</label>
            <select
              value={profileId}
              onChange={(e) => setProfileId(e.target.value)}
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
            >
              {profiles.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name} ({p.payment_method || p.currency})
                </option>
              ))}
            </select>
          </div>
          <div>
            <label className="block text-xs text-slate-400 mb-1">上傳 CSV 檔案</label>
            <label className="flex items-center justify-center gap-2 px-3 py-2 rounded-xl bg-slate-950 border border-dashed border-slate-700 hover:border-emerald-500 text-sm text-slate-300 cursor-pointer">
              <Upload className="w-4 h-4 text-emerald-400" />
              <span className="truncate">{file ? file.name : '揀選 .csv 檔案'}</span>
              <input
                type="file"
                accept=".csv,text/csv"
                onChange={(e) => setFile(e.target.files?.[0] || null)}
                className="hidden"
              />
            </label>
          </div>
        </div>

        {!file && (
          <div>
            <label className="block text-xs text-slate-400 mb-1">或者直接貼上 CSV 內容測試</label>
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
              disabled={detecting || (!file && !csvText.trim())}
              onClick={handleAutoDetect}
              className="flex items-center gap-1.5 px-3.5 py-2 rounded-xl bg-sky-500/20 border border-sky-500/30 text-sky-300 font-semibold text-xs hover:bg-sky-500/30 disabled:opacity-50"
            >
              <Sparkles className="w-3.5 h-3.5" />
              {detecting ? '偵測中...' : t('csv.autoDetect')}
            </button>
            <button
              type="button"
              disabled={loading || (!file && !csvText.trim())}
              onClick={handlePreview}
              className="flex items-center gap-1.5 px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400 disabled:opacity-50"
            >
              <FileSpreadsheet className="w-4 h-4" />
              {loading ? '分析中...' : '預覽對數'}
            </button>
          </div>
        </div>

        {detected && (
          <div className="p-3.5 rounded-xl bg-slate-950 border border-sky-500/30 space-y-2.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="text-xs font-semibold text-sky-300">
                ✨ 自動偵測結果（編碼：{detected.detected_encoding} · 分隔符：{detected.profile.delimiter === '\t' ? 'TAB' : detected.profile.delimiter}
                {detected.used_llm ? ' · AI 輔助' : ''}）
              </div>
              <button
                type="button"
                onClick={() => setDetected(null)}
                className="text-[11px] text-slate-400 hover:text-white"
              >
                關閉
              </button>
            </div>
            <div className="text-xs text-slate-300 grid grid-cols-2 sm:grid-cols-4 gap-2">
              <div>日期欄：<span className="font-mono text-white">{detected.profile.date_column}</span></div>
              <div>商戶欄：<span className="font-mono text-white">{detected.profile.merchant_column}</span></div>
              <div>金額欄：<span className="font-mono text-white">{detected.profile.amount_column}</span></div>
              <div>正負號：<span className="font-mono text-white">{detected.profile.sign_mode}</span></div>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <input
                type="text"
                value={detectName}
                onChange={(e) => setDetectName(e.target.value)}
                placeholder="新 Profile 名稱"
                className="flex-1 min-w-44 px-3 py-1.5 rounded-lg bg-slate-900 border border-slate-700 text-xs text-white"
              />
              <button
                type="button"
                disabled={loading}
                onClick={handleSaveDetectedAndPreview}
                className="px-3.5 py-1.5 rounded-lg bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400"
              >
                存成新 Profile 並預覽
              </button>
            </div>
          </div>
        )}
      </div>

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
                          {r.status}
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
