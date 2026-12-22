import React, { useState } from 'react';
import { Copy, Eye, EyeOff, RefreshCw } from 'lucide-react';
import { api } from '../../api/client';
import { useI18n } from '../../i18n';
import { copyText } from '../../utils/clipboard';
import type { SettingsTabProps } from './types';

export const PushTab: React.FC<SettingsTabProps> = ({ settings, flash, onRefreshAll }) => {
  const { tr } = useI18n();
  const [showAPIKey, setShowAPIKey] = useState(false);
  const pushEndpoint = `${window.location.origin}/api/v1/ingest/push`;

  return (
    <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
      <h2 className="text-sm font-semibold text-white">{tr('Push Webhook / 裝置自動化設定', 'Push Webhook / Device Automation', 'Push Webhook / デバイス自動化')}</h2>
      <div>
        <label className="block text-xs text-slate-400 mb-1">Endpoint URL (POST)</label>
        <div className="flex gap-2">
          <input
            readOnly
            value={pushEndpoint}
            className="flex-1 px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs font-mono text-emerald-300"
          />
          <button
            onClick={() => {
              copyText(pushEndpoint);
              flash(tr('已複製 Endpoint URL', 'Copied Endpoint URL', 'Endpoint URL をコピーしました'));
            }}
            className="px-3 py-2 rounded-xl bg-slate-800 text-slate-200 text-xs flex items-center gap-1"
          >
            <Copy className="w-3.5 h-3.5" /> {tr('複製', 'Copy', 'コピー')}
          </button>
        </div>
      </div>

      <div>
        <label className="block text-xs text-slate-400 mb-1">Ingest API Key (`X-API-Key`)</label>
        <div className="flex gap-2">
          <input
            readOnly
            type={showAPIKey ? 'text' : 'password'}
            value={settings.security.api_key}
            className="flex-1 px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs font-mono text-amber-300"
          />
          <button
            type="button"
            aria-label={showAPIKey ? 'Hide API Key' : 'Show API Key'}
            onClick={() => setShowAPIKey((v) => !v)}
            className="px-3 py-2 rounded-xl bg-slate-800 text-slate-200 text-xs flex items-center gap-1"
          >
            {showAPIKey ? <EyeOff className="w-3.5 h-3.5" /> : <Eye className="w-3.5 h-3.5" />}
          </button>
          <button
            onClick={() => {
              copyText(settings.security.api_key);
              flash(tr('已複製 API Key', 'Copied API Key', 'APIキーをコピーしました'));
            }}
            className="px-3 py-2 rounded-xl bg-slate-800 text-slate-200 text-xs flex items-center gap-1"
          >
            <Copy className="w-3.5 h-3.5" /> {tr('複製', 'Copy', 'コピー')}
          </button>
          <button
            onClick={async () => {
              if (!confirm(tr('重新產生 API Key 會令舊裝置自動化 / Webhook 失效，確定？', 'Regenerating the API key will invalidate existing automations/webhooks. Continue?', 'APIキーを再生成すると既存の自動化が無効になります。続行しますか？'))) return;
              await api.rotateAPIKey();
              onRefreshAll();
              flash(tr('已更新 API Key', 'API Key rotated', 'APIキーを更新しました'));
            }}
            className="px-3 py-2 rounded-xl bg-amber-500/20 text-amber-300 text-xs flex items-center gap-1"
          >
            <RefreshCw className="w-3.5 h-3.5" /> {tr('重設', 'Rotate', '再生成')}
          </button>
        </div>
      </div>

      <div className="p-3 rounded-xl bg-slate-950 border border-slate-800 text-xs text-slate-300 space-y-1.5">
        <div className="font-semibold text-white">
          {tr('自動化轉發設定步驟（支援 iOS 捷徑 / Android Tasker / MacroDroid / 任何 Webhook）：', 'Automation Setup (iOS Shortcuts / Android Tasker / MacroDroid / Webhook):', '自動化転送の設定手順（iOSショートカット / Tasker / MacroDroid 対応）:')}
        </div>
        <ol className="list-decimal list-inside space-y-1 text-slate-400">
          <li>{tr('新增 HTTP 請求動作（例如 iOS 捷徑「取得 URL 的內容」或 Android Tasker HTTP Request）。', 'Add an HTTP Request action (e.g. "Get Contents of URL" in iOS Shortcuts or HTTP Request in Tasker).', 'HTTPリクエストアクションを追加します。')}</li>
          <li>{tr('URL 貼上上面個 Endpoint，方法揀', 'Paste the Endpoint URL above and select method', '上記のEndpoint URLを貼り付け、メソッドに')}{' '}<code className="text-emerald-300">POST</code>.</li>
          <li>{tr('標頭 (Headers) 加', 'Add header', 'ヘッダーに')}{' '}<code className="text-emerald-300">X-API-Key</code> = {tr('上面嘅 API Key。', 'the API key above.', '上記のAPIキーを設定。')}</li>
          <li>{tr('要求內文揀 JSON（加 app、title、body），或直接傳純文字 text 都得。', 'Send JSON body with app, title, body — or a plain text field.', 'JSONボディに app, title, body（または text）を指定して送信します。')}</li>
        </ol>
      </div>
    </div>
  );
};
