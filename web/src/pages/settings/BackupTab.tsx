import React, { useState } from 'react';
import { AlertTriangle, Download, Upload } from 'lucide-react';
import { api } from '../../api/client';
import { useI18n } from '../../i18n';
import type { SettingsTabProps } from './types';

export const BackupTab: React.FC<SettingsTabProps> = ({ flash, onRefreshAll }) => {
  const { tr } = useI18n();
  const [dbBackupBusy, setDbBackupBusy] = useState(false);
  const [includeSecrets, setIncludeSecrets] = useState(false);

  const handleDownloadDBBackup = async () => {
    setDbBackupBusy(true);
    try {
      await api.downloadDatabaseBackup();
      flash(tr('✅ 已開始下載完整 SQLite 資料庫備份 (.db)', '✅ Full SQLite database backup download started', '✅ SQLite データベースバックアップのダウンロードを開始しました'));
    } catch (err) {
      flash(`${tr('❌ 下載備份失敗：', '❌ Backup download failed: ', '❌ バックアップ失敗: ')}${err instanceof Error ? err.message : 'error'}`);
    } finally {
      setDbBackupBusy(false);
    }
  };

  const handleExport = async () => {
    try {
      const data = await api.exportConfig(includeSecrets);
      const blob = new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `moneyeasy-config-${new Date().toISOString().slice(0, 10)}.json`;
      a.click();
      URL.revokeObjectURL(url);
    } catch (err) {
      flash(`${tr('❌ 匯出失敗：', '❌ Export failed: ', '❌ エクスポート失敗: ')}${err instanceof Error ? err.message : 'error'}`);
    }
  };

  const handleImport = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    try {
      const text = await file.text();
      await api.importConfig(JSON.parse(text));
      onRefreshAll();
      flash(tr('✅ 已匯入設定及規則', '✅ Settings and rules imported', '✅ 設定とルールをインポートしました'));
    } catch (err) {
      flash(`${tr('❌ 匯入失敗：', '❌ Import failed: ', '❌ インポート失敗: ')}${err instanceof Error ? err.message : 'invalid json'}`);
    }
  };

  return (
    <div className="space-y-4">
      <div className="p-5 rounded-2xl bg-slate-900 border border-emerald-500/30 space-y-3">
        <div>
          <h2 className="text-sm font-semibold text-white">
            {tr('完整資料庫備份 (SQLite .db)', 'Full Database Backup (SQLite .db)', '完全データベースバックアップ (SQLite .db)')}
          </h2>
          <p className="text-xs text-slate-400 mt-1">
            {tr(
              '透過 SQLite VACUUM INTO 安全建立一致性快照，完整包含所有交易紀錄、事件匣、分類、規則、固定帳單同設定，適合搬機或定期冷備份。',
              'Creates a safe, consistent SQLite snapshot via VACUUM INTO containing all transactions, event inbox history, categories, rules, recurring bills, and settings.',
              'SQLite の VACUUM INTO で整合性のあるスナップショットを作成します。全取引、受信ボックス、カテゴリ、ルール、定期取引、設定をすべて含みます。',
            )}
          </p>
        </div>
        <div className="pt-1">
          <button
            type="button"
            disabled={dbBackupBusy}
            onClick={handleDownloadDBBackup}
            className="flex items-center gap-1.5 px-4 py-2 rounded-xl bg-emerald-500 hover:bg-emerald-400 disabled:opacity-50 text-xs font-semibold text-slate-950 transition"
          >
            <Download className="w-4 h-4" />
            {dbBackupBusy
              ? tr('正在建立資料庫快照...', 'Creating snapshot...', 'スナップショット作成中...')
              : tr('下載完整資料庫 (.db)', 'Download Full Database (.db)', '完全データベースをダウンロード (.db)')}
          </button>
        </div>
      </div>

      <div className="p-5 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
        <div>
          <h2 className="text-sm font-semibold text-white">{tr('設定及規則備份 (Export / Import JSON)', 'Backup & Restore Config (JSON)', '設定・ルールのバックアップ (JSON)')}</h2>
          <p className="text-xs text-slate-400 mt-1">
            {tr(
              '匯出或還原所有分類、規則、通知目標、CSV 格式與系統設定（唔包含交易明細，交易明細請到「交易紀錄」匯出 CSV，或用上面下載完整 .db）。',
              'Export or restore all categories, rules, notification targets, CSV profiles, and system settings (excludes transactions; export CSV from Transactions or use the full .db backup above).',
              'カテゴリ、ルール、通知先、CSVテンプレート、システム設定をエクスポート／復元します（取引履歴は上の .db バックアップまたは取引ページのCSV出力を利用してください）。',
            )}
          </p>
        </div>

        <label className="flex items-center gap-2 text-xs text-slate-300 cursor-pointer">
          <input
            type="checkbox"
            checked={includeSecrets}
            onChange={(e) => setIncludeSecrets(e.target.checked)}
          />
          {tr(
            '包含敏感密鑰（API Key / IMAP 密碼 / Bot Token / Webhook Headers）',
            'Include secrets (API keys / IMAP passwords / Bot tokens / Webhook headers)',
            '機密情報を含める（APIキー / IMAPパスワード / Botトークン / Webhookヘッダー）',
          )}
        </label>

        {includeSecrets && (
          <div className="flex items-start gap-2 p-3 rounded-xl bg-amber-500/10 border border-amber-500/30 text-amber-300 text-xs">
            <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" />
            <span>
              {tr(
                '匯出檔案將包含明文密碼同 API Key，請妥善保存，切勿公開上傳或分享。',
                'The exported JSON will contain plaintext passwords and API keys. Store it securely and never share it publicly.',
                '出力されるJSONには平文のパスワードやAPIキーが含まれます。厳重に保管し、絶対に共有しないでください。',
              )}
            </span>
          </div>
        )}

        <div className="flex flex-wrap gap-2.5 pt-1">
          <button
            type="button"
            onClick={handleExport}
            className="flex items-center gap-1.5 px-4 py-2 rounded-xl bg-slate-800 hover:bg-slate-700 text-xs font-medium text-white transition"
          >
            <Download className="w-4 h-4" /> {tr('匯出所有設定 JSON', 'Export Settings JSON', '設定 JSON を出力')}
          </button>
          <label className="flex items-center gap-1.5 px-4 py-2 rounded-xl bg-emerald-500/20 hover:bg-emerald-500/30 border border-emerald-500/30 text-xs font-medium text-emerald-300 cursor-pointer transition">
            <Upload className="w-4 h-4" /> {tr('匯入設定 JSON', 'Import Settings JSON', '設定 JSON を読込')}
            <input type="file" accept="application/json" onChange={handleImport} className="hidden" />
          </label>
        </div>
      </div>
    </div>
  );
};
