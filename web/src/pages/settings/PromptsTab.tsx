import React, { useEffect, useState } from 'react';
import { RotateCcw } from 'lucide-react';
import { api } from '../../api/client';
import { useI18n } from '../../i18n';
import type { SettingsTabProps } from './types';

export const PromptsTab: React.FC<SettingsTabProps> = ({ settings, flash, onRefreshAll }) => {
  const { tr } = useI18n();
  const [llm, setLLM] = useState(settings.llm);

  useEffect(() => {
    setLLM(settings.llm);
  }, [settings.llm]);

  const savePrompts = async (e: React.FormEvent) => {
    e.preventDefault();
    await api.updateLLMSettings(llm);
    onRefreshAll();
    flash(tr('✅ 已儲存 AI Prompt 設定', '✅ AI Prompts saved', '✅ AIプロンプトを保存しました'));
  };

  const resetLLMPrompts = async () => {
    try {
      const defaults = await api.getLLMDefaults();
      setLLM({
        ...llm,
        extraction_system_prompt: defaults.extraction_system_prompt,
        report_system_prompt: defaults.report_system_prompt,
        csv_categorize_system_prompt: defaults.csv_categorize_system_prompt,
        csv_detect_system_prompt: defaults.csv_detect_system_prompt,
      });
      flash(tr('↩️ 已載入預設系統 Prompt（記得按「儲存 Prompt 設定」）', '↩️ Loaded default prompts (click Save to apply)', '↩️ デフォルトプロンプトを読み込みました（保存を押してください）'));
    } catch (err) {
      flash(`${tr('❌ 讀取預設 Prompt 失敗: ', '❌ Failed to load defaults: ', '❌ 読込失敗: ')}${(err as Error).message}`);
    }
  };

  return (
    <form onSubmit={savePrompts} className="space-y-4">
      <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-sm font-semibold text-white">{tr('AI Prompt 管理', 'AI Prompts', 'AI プロンプト管理')}</h2>
            <p className="text-xs text-slate-400 mt-0.5">
              {tr(
                '集中編輯系統內全部 4 個 AI 任務嘅 System Prompt 同額外指令，修改後即時套用。',
                'Edit custom instructions and all 4 system prompts used across the app.',
                'アプリ内の4つのAIタスクのシステムプロンプトと追加指示を一括管理します。',
              )}
            </p>
          </div>
          <button
            type="button"
            onClick={resetLLMPrompts}
            className="flex items-center gap-1.5 px-3 py-1.5 rounded-xl bg-slate-800 text-slate-200 text-xs hover:bg-slate-700"
          >
            <RotateCcw className="w-3.5 h-3.5" />
            {tr('重設全部為預設 Prompt', 'Reset All to Defaults', 'すべてデフォルトに戻す')}
          </button>
        </div>

        <div>
          <label className="block text-xs font-medium text-slate-300 mb-1">
            {tr('額外自訂指令（Custom Instructions）', 'Custom Instructions', '追加カスタム指示')}
          </label>
          <p className="text-[11px] text-slate-400 mb-1.5">
            {tr('會透過', 'Injected into the Extraction Prompt via', '抽出プロンプトの')}{' '}
            <code className="text-emerald-300">{'{{custom_instructions}}'}</code>{' '}
            {tr('自動注入「記帳擷取 Prompt」，適合加入個人規則（例如排除特定通知或指定付款方式）。', '— ideal for personal rules like ignoring certain alerts or mapping payment methods.', 'に自動挿入されます。')}
          </p>
          <textarea
            rows={3}
            value={llm.custom_instructions}
            onChange={(e) => setLLM({ ...llm, custom_instructions: e.target.value })}
            className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
        </div>
      </div>

      <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <label className="text-sm font-semibold text-white">
            {tr('1. 記帳擷取 System Prompt', '1. Expense Extraction System Prompt', '1. 取引抽出システムプロンプト')}
          </label>
          <span className="text-[11px] px-2 py-0.5 rounded-full bg-slate-800 text-slate-300">
            {tr('Push / Email / 快捷輸入 / Telegram Bot 共用', 'Push / Email / Quick Entry / Telegram Bot', 'Push / メール / クイック入力 / Telegram Bot 共通')}
          </span>
        </div>
        <p className="text-[11px] text-slate-400">
          {tr('支援佔位符：', 'Placeholders: ', 'プレースホルダー: ')}
          <code className="text-emerald-300">{'{{default_currency}}'}</code>,{' '}
          <code className="text-emerald-300">{'{{timezone}}'}</code>,{' '}
          <code className="text-emerald-300">{'{{categories}}'}</code>,{' '}
          <code className="text-emerald-300">{'{{payment_methods}}'}</code>,{' '}
          <code className="text-emerald-300">{'{{custom_instructions}}'}</code>
        </p>
        <textarea
          rows={9}
          value={llm.extraction_system_prompt || ''}
          onChange={(e) => setLLM({ ...llm, extraction_system_prompt: e.target.value })}
          className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs font-mono text-slate-100"
        />
      </div>

      <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <label className="text-sm font-semibold text-white">
            {tr('2. AI 消費報告點評 System Prompt', '2. Report Commentary System Prompt', '2. レポートAIコメント プロンプト')}
          </label>
          <span className="text-[11px] px-2 py-0.5 rounded-full bg-slate-800 text-slate-300">
            {tr('日報 / 週報 / 月報共用', 'Daily / Weekly / Monthly Reports', '日次・週次・月次レポート共通')}
          </span>
        </div>
        <p className="text-[11px] text-slate-400">
          {tr('控制定時報告嘅 AI 總結語氣、語言同字數限制。', 'Controls tone, language, and length of AI summaries in scheduled reports.', '定期レポートのAIサマリーの口調・言語・長さを制御します。')}
        </p>
        <textarea
          rows={4}
          value={llm.report_system_prompt || ''}
          onChange={(e) => setLLM({ ...llm, report_system_prompt: e.target.value })}
          className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs font-mono text-slate-100"
        />
      </div>

      <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <label className="text-sm font-semibold text-white">
            {tr('3. CSV 批次自動分類 System Prompt', '3. CSV Batch Categorization System Prompt', '3. CSV一括自動分類プロンプト')}
          </label>
          <span className="text-[11px] px-2 py-0.5 rounded-full bg-slate-800 text-slate-300">
            {tr('CSV 預覽時分類未知商戶', 'Categorizes unknown merchants in CSV preview', 'CSVプレビュー時の未知店舗分類')}
          </span>
        </div>
        <p className="text-[11px] text-slate-400">
          {tr('支援佔位符：', 'Placeholder: ', 'プレースホルダー: ')}
          <code className="text-emerald-300">{'{{categories}}'}</code>
          {tr('，要求模型回傳 JSON object 對應商戶名至分類名。', ' — expects a JSON object mapping merchant names to category names.', '（店舗名→カテゴリ名のJSONを返します）')}
        </p>
        <textarea
          rows={4}
          value={llm.csv_categorize_system_prompt || ''}
          onChange={(e) => setLLM({ ...llm, csv_categorize_system_prompt: e.target.value })}
          className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs font-mono text-slate-100"
        />
      </div>

      <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <label className="text-sm font-semibold text-white">
            {tr('4. CSV 自動偵測欄位 System Prompt', '4. CSV Schema Auto-Detection System Prompt', '4. CSV列自動検出プロンプト')}
          </label>
          <span className="text-[11px] px-2 py-0.5 rounded-full bg-slate-800 text-slate-300">
            {tr('CSV 匯入自動識別欄位用', 'Detects columns on unknown CSV uploads', 'CSV取込時の列自動検出用')}
          </span>
        </div>
        <p className="text-[11px] text-slate-400">
          {tr('當啟發式規則未能辨認銀行 CSV 標題時，交由 LLM 推斷', 'Used when heuristics cannot infer CSV headers — asks LLM for', 'ヒューリスティックで判別できないCSVの列をLLMで推論します: ')}{' '}
          <code className="text-emerald-300">date_column</code>, <code className="text-emerald-300">merchant_column</code>, <code className="text-emerald-300">amount_column</code>, <code className="text-emerald-300">type_column</code>, <code className="text-emerald-300">sign_mode</code>.
        </p>
        <textarea
          rows={5}
          value={llm.csv_detect_system_prompt || ''}
          onChange={(e) => setLLM({ ...llm, csv_detect_system_prompt: e.target.value })}
          className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs font-mono text-slate-100"
        />
      </div>

      <div className="flex items-center gap-2">
        <button
          type="submit"
          className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400"
        >
          {tr('儲存 Prompt 設定', 'Save Prompts', 'プロンプトを保存')}
        </button>
      </div>
    </form>
  );
};
