import React, { useEffect, useState } from 'react';
import { ChevronDown, Play, RefreshCw, Sparkles } from 'lucide-react';
import { api } from '../../api/client';
import { useI18n } from '../../i18n';
import type { LLMProviderMeta } from '../../types';
import type { SettingsTabProps } from './types';

interface LLMTabProps extends SettingsTabProps {
  onOpenPrompts: () => void;
}

export const LLMTab: React.FC<LLMTabProps> = ({ settings, flash, onRefreshAll, onOpenPrompts }) => {
  const { tr } = useI18n();
  const [llm, setLLM] = useState(settings.llm);
  const [llmProviders, setLlmProviders] = useState<LLMProviderMeta[]>([]);
  const [dynamicModels, setDynamicModels] = useState<string[]>([]);
  const [customModelMode, setCustomModelMode] = useState(false);
  const [loadingModels, setLoadingModels] = useState(false);
  const [modelsError, setModelsError] = useState('');
  const [llmTesting, setLlmTesting] = useState(false);
  const [llmTestSample, setLlmTestSample] = useState('You spent 85.00 at Coffee Shop using Credit Card.');
  const [llmTestResult, setLlmTestResult] = useState<{
    ok: boolean;
    provider?: string;
    latency_ms: number;
    error?: string;
    result?: unknown;
  } | null>(null);

  const [fbDynamicModels, setFbDynamicModels] = useState<string[]>([]);
  const [fbCustomModelMode, setFbCustomModelMode] = useState(false);
  const [fbLoadingModels, setFbLoadingModels] = useState(false);
  const [fbModelsError, setFbModelsError] = useState('');
  const [fbTesting, setFbTesting] = useState(false);
  const [fbTestResult, setFbTestResult] = useState<{
    ok: boolean;
    provider?: string;
    latency_ms: number;
    error?: string;
    result?: unknown;
  } | null>(null);

  useEffect(() => {
    setLLM(settings.llm);
  }, [settings.llm]);

  useEffect(() => {
    api.listLLMProviders().then(setLlmProviders).catch(() => {});
  }, []);

  const fetchLLMModels = async (
    override?: { provider: string; api_key?: string; base_url?: string },
    silent = false,
  ) => {
    const target = override || {
      provider: llm.provider,
      api_key: llm.api_key,
      base_url: llm.base_url,
    };
    setLoadingModels(true);
    setModelsError('');
    try {
      const res = await api.listLLMModels(target);
      const list = res.models || [];
      setDynamicModels(list);
      if (!silent) {
        flash(
          tr(
            `✅ 已從 Provider 載入 ${list.length} 個可用模型`,
            `✅ Loaded ${list.length} models from provider`,
            `✅ プロバイダーから ${list.length} 件のモデルを取得しました`,
          ),
        );
      }
    } catch (err) {
      setDynamicModels([]);
      setModelsError((err as Error).message);
    } finally {
      setLoadingModels(false);
    }
  };

  useEffect(() => {
    fetchLLMModels(undefined, true);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [llm.provider]);

  const saveLLM = async (e: React.FormEvent) => {
    e.preventDefault();
    await api.updateLLMSettings(llm);
    onRefreshAll();
    flash(tr('✅ 已儲存 LLM 設定', '✅ LLM settings saved', '✅ LLM設定を保存しました'));
  };

  const testLLMConnection = async () => {
    setLlmTesting(true);
    setLlmTestResult(null);
    try {
      setLlmTestResult(await api.testLLM(llm, llmTestSample, 'primary'));
    } catch (err) {
      setLlmTestResult({ ok: false, latency_ms: 0, error: (err as Error).message });
    } finally {
      setLlmTesting(false);
    }
  };

  const fetchFallbackLLMModels = async (silent = false) => {
    const provider = llm.fallback_provider || 'openai';
    setFbLoadingModels(true);
    setFbModelsError('');
    try {
      const res = await api.listLLMModels({
        provider,
        api_key: llm.fallback_api_key,
        base_url: llm.fallback_base_url,
        slot: 'fallback',
      });
      const list = res.models || [];
      setFbDynamicModels(list);
      if (!silent) {
        flash(
          tr(
            `✅ 已從備用 Provider 載入 ${list.length} 個可用模型`,
            `✅ Loaded ${list.length} models from fallback provider`,
            `✅ フォールバックプロバイダーから ${list.length} 件のモデルを取得しました`,
          ),
        );
      }
    } catch (err) {
      setFbDynamicModels([]);
      setFbModelsError((err as Error).message);
    } finally {
      setFbLoadingModels(false);
    }
  };

  const testFallbackLLMConnection = async () => {
    setFbTesting(true);
    setFbTestResult(null);
    try {
      setFbTestResult(await api.testLLM(llm, llmTestSample, 'fallback'));
    } catch (err) {
      setFbTestResult({ ok: false, latency_ms: 0, error: (err as Error).message });
    } finally {
      setFbTesting(false);
    }
  };

  return (
    <form onSubmit={saveLLM} className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3.5">
      <h2 className="text-sm font-semibold text-white">{tr('Multi-Provider LLM 設定', 'Multi-Provider LLM Settings', 'LLM プロバイダー設定')}</h2>
      <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <div>
          <label className="block text-xs text-slate-400 mb-1">Provider</label>
          <select
            value={llm.provider}
            onChange={(e) => {
              const nextId = e.target.value;
              setDynamicModels([]);
              setCustomModelMode(false);
              setModelsError('');
              setLLM({ ...llm, provider: nextId, model: '' });
            }}
            className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          >
            {llmProviders.length > 0 ? (
              llmProviders.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))
            ) : (
              <>
                <option value="gemini">Google Gemini</option>
                <option value="openai">OpenAI</option>
                <option value="anthropic">Anthropic Claude</option>
                <option value="openai_compatible">OpenAI-Compatible (Ollama / OpenRouter / DeepSeek)</option>
              </>
            )}
          </select>
        </div>
        <div>
          <div className="flex items-center justify-between gap-2 mb-1">
            <label className="block text-xs text-slate-400">
              {tr('Model 模型', 'Model', 'モデル')}
              {dynamicModels.length > 0 && (
                <span className="ml-1.5 text-[10px] text-emerald-400">({dynamicModels.length})</span>
              )}
            </label>
            <button
              type="button"
              disabled={loadingModels}
              onClick={() => fetchLLMModels(undefined, false)}
              className="inline-flex items-center gap-1 px-2 py-0.5 rounded-lg bg-emerald-500/15 border border-emerald-500/30 text-[11px] font-medium text-emerald-300 hover:bg-emerald-500/25 disabled:opacity-50"
            >
              <RefreshCw className={`w-3 h-3 ${loadingModels ? 'animate-spin' : ''}`} />
              {loadingModels
                ? tr('載入中...', 'Loading...', '取得中...')
                : tr('重新載入模型清單', 'Fetch Models', 'モデル一覧を取得')}
            </button>
          </div>
          {(() => {
            const activeProvider = llmProviders.find((p) => p.id === llm.provider);
            const availableModels = dynamicModels.length > 0 ? dynamicModels : activeProvider?.models || [];
            const isCustomModel =
              customModelMode || (availableModels.length > 0 && llm.model !== '' && !availableModels.includes(llm.model));
            const selectVal = isCustomModel ? '__custom__' : llm.model;
            return (
              <div className="space-y-2">
                {availableModels.length > 0 && (
                  <select
                    value={selectVal}
                    onChange={(e) => {
                      if (e.target.value === '__custom__') {
                        setCustomModelMode(true);
                        setLLM({ ...llm, model: '' });
                      } else {
                        setCustomModelMode(false);
                        setLLM({ ...llm, model: e.target.value });
                      }
                    }}
                    className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                  >
                    <option value="">{tr('-- 請揀選模型 --', '-- Select a model --', '-- モデルを選択 --')}</option>
                    {availableModels.map((m) => (
                      <option key={m} value={m}>
                        {m}
                      </option>
                    ))}
                    <option value="__custom__">{tr('✏️ 自訂模型名稱 (Custom)...', '✏️ Custom model name...', '✏️ カスタムモデル名...')}</option>
                  </select>
                )}
                {(availableModels.length === 0 || isCustomModel) && (
                  <input
                    type="text"
                    value={llm.model}
                    onChange={(e) => setLLM({ ...llm, model: e.target.value })}
                    placeholder={tr(
                      '輸入模型名稱，或填妥 API Key 後按右上角動態載入',
                      'Enter model name or click Fetch Models above',
                      'モデル名を入力、または上から一覧を取得',
                    )}
                    className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                  />
                )}
                {modelsError && <div className="text-[11px] text-amber-300 break-all">{modelsError}</div>}
              </div>
            );
          })()}
        </div>
        <div>
          <label className="block text-xs text-slate-400 mb-1">{tr('API Key（或留空使用環境變數）', 'API Key (or leave blank to use env var)', 'APIキー（空欄時は環境変数を使用）')}</label>
          <input
            type="password"
            value={llm.api_key}
            onChange={(e) => setLLM({ ...llm, api_key: e.target.value })}
            onBlur={() => {
              if (llm.api_key.trim()) fetchLLMModels(undefined, true);
            }}
            className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
        </div>
        <div>
          <label className="block text-xs text-slate-400 mb-1">{tr('自訂 Base URL（Ollama / Proxy 用）', 'Custom Base URL (for Ollama / Proxy)', 'カスタム Base URL（Ollama / Proxy 用）')}</label>
          <input
            type="text"
            value={llm.base_url}
            onChange={(e) => setLLM({ ...llm, base_url: e.target.value })}
            onBlur={() => {
              if (llm.base_url.trim()) fetchLLMModels(undefined, true);
            }}
            placeholder="e.g. http://ollama:11434/v1"
            className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
        </div>
      </div>

      <div>
        <label className="block text-xs text-slate-400 mb-1">
          {tr(
            `信心度門檻 (Confidence Threshold: ${llm.confidence_threshold.toFixed(2)}) — 低於此值會入 Needs Review`,
            `Confidence Threshold: ${llm.confidence_threshold.toFixed(2)} — items below this go to Needs Review`,
            `信頼度しきい値: ${llm.confidence_threshold.toFixed(2)}（下回る場合は要確認へ）`,
          )}
        </label>
        <input
          type="range"
          min="0.1"
          max="0.95"
          step="0.05"
          value={llm.confidence_threshold}
          onChange={(e) => setLLM({ ...llm, confidence_threshold: Number(e.target.value) })}
          className="w-full accent-emerald-500"
        />
      </div>

      {/* Fallback LLM Provider */}
      <div className="p-3.5 rounded-xl bg-slate-950/60 border border-slate-800 space-y-3">
        <div className="flex items-start justify-between gap-3">
          <div>
            <div className="text-xs font-semibold text-white">
              {tr('備用 LLM Provider（Fallback）', 'Fallback LLM Provider', 'フォールバック LLM プロバイダー')}
            </div>
            <div className="text-[11px] text-slate-400 mt-0.5">
              {tr(
                '當主要 LLM 遇上 429 限流、斷線或回傳錯誤時，自動切換去備用 Provider 解析。',
                'Automatically switches to this backup provider if the primary LLM fails or hits rate limits.',
                'メインLLMがレート制限や障害で失敗した際、自動的にこの予備プロバイダーに切り替えます。',
              )}
            </div>
          </div>
          <label className="inline-flex items-center gap-2 text-xs text-slate-200 cursor-pointer shrink-0">
            <input
              type="checkbox"
              checked={Boolean(llm.fallback_enabled)}
              onChange={(e) => {
                const enabled = e.target.checked;
                setLLM({
                  ...llm,
                  fallback_enabled: enabled,
                  fallback_provider: llm.fallback_provider || (enabled ? 'openai' : ''),
                });
              }}
              className="accent-emerald-500"
            />
            {tr('啟用', 'Enable', '有効')}
          </label>
        </div>

        {llm.fallback_enabled && (
          <div className="space-y-3 pt-2 border-t border-slate-800/80">
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label className="block text-xs text-slate-400 mb-1">
                  {tr('備用 Provider', 'Fallback Provider', 'フォールバック Provider')}
                </label>
                <select
                  value={llm.fallback_provider || 'openai'}
                  onChange={(e) => {
                    const nextId = e.target.value;
                    setFbDynamicModels([]);
                    setFbCustomModelMode(false);
                    setFbModelsError('');
                    setLLM({ ...llm, fallback_provider: nextId, fallback_model: '' });
                  }}
                  className="w-full px-3 py-2 rounded-xl bg-slate-900 border border-slate-700 text-sm text-white"
                >
                  {llmProviders.length > 0 ? (
                    llmProviders.map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.name}
                      </option>
                    ))
                  ) : (
                    <>
                      <option value="gemini">Google Gemini</option>
                      <option value="openai">OpenAI</option>
                      <option value="anthropic">Anthropic Claude</option>
                      <option value="openai_compatible">OpenAI-Compatible (Ollama / OpenRouter / DeepSeek)</option>
                    </>
                  )}
                </select>
              </div>
              <div>
                <div className="flex items-center justify-between gap-2 mb-1">
                  <label className="block text-xs text-slate-400">
                    {tr('備用 Model 模型', 'Fallback Model', 'フォールバックモデル')}
                    {fbDynamicModels.length > 0 && (
                      <span className="ml-1.5 text-[10px] text-emerald-400">({fbDynamicModels.length})</span>
                    )}
                  </label>
                  <button
                    type="button"
                    disabled={fbLoadingModels}
                    onClick={() => fetchFallbackLLMModels(false)}
                    className="inline-flex items-center gap-1 px-2 py-0.5 rounded-lg bg-emerald-500/15 border border-emerald-500/30 text-[11px] font-medium text-emerald-300 hover:bg-emerald-500/25 disabled:opacity-50"
                  >
                    <RefreshCw className={`w-3 h-3 ${fbLoadingModels ? 'animate-spin' : ''}`} />
                    {fbLoadingModels
                      ? tr('載入中...', 'Loading...', '取得中...')
                      : tr('重新載入模型清單', 'Fetch Models', 'モデル一覧を取得')}
                  </button>
                </div>
                {(() => {
                  const fbProvider = llmProviders.find((p) => p.id === (llm.fallback_provider || 'openai'));
                  const availableModels = fbDynamicModels.length > 0 ? fbDynamicModels : fbProvider?.models || [];
                  const curModel = llm.fallback_model || '';
                  const isCustomModel =
                    fbCustomModelMode || (availableModels.length > 0 && curModel !== '' && !availableModels.includes(curModel));
                  const selectVal = isCustomModel ? '__custom__' : curModel;
                  return (
                    <div className="space-y-2">
                      {availableModels.length > 0 && (
                        <select
                          value={selectVal}
                          onChange={(e) => {
                            if (e.target.value === '__custom__') {
                              setFbCustomModelMode(true);
                              setLLM({ ...llm, fallback_model: '' });
                            } else {
                              setFbCustomModelMode(false);
                              setLLM({ ...llm, fallback_model: e.target.value });
                            }
                          }}
                          className="w-full px-3 py-2 rounded-xl bg-slate-900 border border-slate-700 text-sm text-white"
                        >
                          <option value="">{tr('-- 請揀選模型 --', '-- Select a model --', '-- モデルを選択 --')}</option>
                          {availableModels.map((m) => (
                            <option key={m} value={m}>
                              {m}
                            </option>
                          ))}
                          <option value="__custom__">{tr('✏️ 自訂模型名稱 (Custom)...', '✏️ Custom model name...', '✏️ カスタムモデル名...')}</option>
                        </select>
                      )}
                      {(availableModels.length === 0 || isCustomModel) && (
                        <input
                          type="text"
                          value={curModel}
                          onChange={(e) => setLLM({ ...llm, fallback_model: e.target.value })}
                          placeholder={tr(
                            '輸入備用模型名稱，或按右上角動態載入',
                            'Enter fallback model name or fetch above',
                            'モデル名を入力、または上から一覧を取得',
                          )}
                          className="w-full px-3 py-2 rounded-xl bg-slate-900 border border-slate-700 text-sm text-white"
                        />
                      )}
                      {fbModelsError && <div className="text-[11px] text-amber-300 break-all">{fbModelsError}</div>}
                    </div>
                  );
                })()}
              </div>
              <div>
                <label className="block text-xs text-slate-400 mb-1">
                  {tr('備用 API Key（或留空使用環境變數）', 'Fallback API Key (or env var)', 'フォールバック APIキー（空欄時は環境変数）')}
                </label>
                <input
                  type="password"
                  value={llm.fallback_api_key || ''}
                  onChange={(e) => setLLM({ ...llm, fallback_api_key: e.target.value })}
                  onBlur={() => {
                    if ((llm.fallback_api_key || '').trim()) fetchFallbackLLMModels(true);
                  }}
                  className="w-full px-3 py-2 rounded-xl bg-slate-900 border border-slate-700 text-sm text-white"
                />
              </div>
              <div>
                <label className="block text-xs text-slate-400 mb-1">
                  {tr('備用 Base URL（Ollama / Proxy 用）', 'Fallback Base URL (for Ollama / Proxy)', 'フォールバック Base URL')}
                </label>
                <input
                  type="text"
                  value={llm.fallback_base_url || ''}
                  onChange={(e) => setLLM({ ...llm, fallback_base_url: e.target.value })}
                  onBlur={() => {
                    if ((llm.fallback_base_url || '').trim()) fetchFallbackLLMModels(true);
                  }}
                  placeholder="e.g. http://ollama:11434/v1"
                  className="w-full px-3 py-2 rounded-xl bg-slate-900 border border-slate-700 text-sm text-white"
                />
              </div>
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <button
                type="button"
                onClick={testFallbackLLMConnection}
                disabled={fbTesting}
                className="flex items-center justify-center gap-1.5 px-3.5 py-1.5 rounded-xl bg-sky-500/20 border border-sky-500/30 text-sky-300 text-xs font-semibold hover:bg-sky-500/30 disabled:opacity-50"
              >
                <Play className="w-3.5 h-3.5" />
                {fbTesting
                  ? tr('測試備用 LLM 中...', 'Testing fallback...', 'テスト中...')
                  : tr('測試備用 LLM', 'Test Fallback LLM', 'フォールバック LLM テスト')}
              </button>
            </div>

            {fbTestResult && (
              <div
                className={`p-3 rounded-xl border text-xs space-y-1 ${
                  fbTestResult.ok
                    ? 'bg-emerald-500/10 border-emerald-500/30 text-emerald-200'
                    : 'bg-red-500/10 border-red-500/30 text-red-200'
                }`}
              >
                <div className="font-semibold">
                  {fbTestResult.ok
                    ? tr(
                        `✅ 備用 LLM 回應成功（${fbTestResult.provider || llm.fallback_provider}，耗時 ${fbTestResult.latency_ms} ms）`,
                        `✅ Fallback LLM responded (${fbTestResult.provider || llm.fallback_provider}, ${fbTestResult.latency_ms} ms)`,
                        `✅ フォールバック LLM 応答成功（${fbTestResult.provider || llm.fallback_provider}、${fbTestResult.latency_ms} ms）`,
                      )
                    : tr(
                        `❌ 備用 LLM 連線或解析失敗（耗時 ${fbTestResult.latency_ms} ms）`,
                        `❌ Fallback LLM failed (${fbTestResult.latency_ms} ms)`,
                        `❌ フォールバック LLM 接続または解析に失敗（${fbTestResult.latency_ms} ms）`,
                      )}
                </div>
                {fbTestResult.error && <div className="break-all">{fbTestResult.error}</div>}
                {fbTestResult.result !== undefined && (
                  <pre className="mt-1 p-2 rounded bg-slate-950/80 text-[11px] overflow-x-auto text-slate-200">
                    {JSON.stringify(fbTestResult.result, null, 2)}
                  </pre>
                )}
              </div>
            )}
          </div>
        )}
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2 p-3 rounded-xl bg-slate-950/60 border border-slate-800/90 text-xs">
        <span className="text-slate-400">
          {tr(
            '想修改記帳擷取、消費報告、CSV 分類或 CSV 欄位偵測嘅系統 Prompt？',
            'Want to customize extraction, report, CSV categorization, or CSV detection prompts?',
            '抽出・レポート・CSV分類・CSV列検出のプロンプトを編集しますか？',
          )}
        </span>
        <button
          type="button"
          onClick={onOpenPrompts}
          className="inline-flex items-center gap-1.5 text-emerald-300 hover:text-emerald-200 font-medium"
        >
          <Sparkles className="w-3.5 h-3.5" />
          {tr('前往 AI Prompt 管理 →', 'Open AI Prompts →', 'AI プロンプト管理へ →')}
        </button>
      </div>

      <details className="group p-3.5 rounded-xl bg-slate-950/70 border border-slate-800">
        <summary className="cursor-pointer list-none flex items-center justify-between text-xs font-semibold text-slate-300">
          <span>{tr('測試目前畫面設定（無需先儲存）', 'Test current form settings (without saving)', '現在の設定をテスト（保存不要）')}</span>
          <ChevronDown className="w-4 h-4 text-slate-400 transition-transform group-open:rotate-180" />
        </summary>
        <div className="space-y-2.5 mt-2.5">
          <div className="flex flex-col sm:flex-row gap-2">
            <input
              type="text"
              value={llmTestSample}
              onChange={(e) => setLlmTestSample(e.target.value)}
              placeholder={tr('輸入測試消費句子...', 'Enter a sample expense message...', 'テスト用の支出メッセージを入力...')}
              className="flex-1 px-3 py-2 rounded-xl bg-slate-900 border border-slate-700 text-xs text-white"
            />
            <button
              type="button"
              onClick={testLLMConnection}
              disabled={llmTesting}
              className="flex items-center justify-center gap-1.5 px-3.5 py-2 rounded-xl bg-sky-500/20 border border-sky-500/30 text-sky-300 text-xs font-semibold hover:bg-sky-500/30 disabled:opacity-50"
            >
              <Play className="w-3.5 h-3.5" />
              {llmTesting ? tr('測試 LLM 中...', 'Testing LLM...', 'テスト中...') : tr('測試 LLM 連線', 'Test LLM Connection', 'LLM 接続テスト')}
            </button>
          </div>
          {llmTestResult && (
            <div
              className={`p-3 rounded-xl border text-xs space-y-1 ${
                llmTestResult.ok
                  ? 'bg-emerald-500/10 border-emerald-500/30 text-emerald-200'
                  : 'bg-red-500/10 border-red-500/30 text-red-200'
              }`}
            >
              <div className="font-semibold">
                {llmTestResult.ok
                  ? tr(
                      `✅ LLM 回應成功（${llmTestResult.provider || llm.provider}，耗時 ${llmTestResult.latency_ms} ms）`,
                      `✅ LLM responded (${llmTestResult.provider || llm.provider}, ${llmTestResult.latency_ms} ms)`,
                      `✅ LLM 応答成功（${llmTestResult.provider || llm.provider}、${llmTestResult.latency_ms} ms）`,
                    )
                  : tr(
                      `❌ LLM 連線或解析失敗（耗時 ${llmTestResult.latency_ms} ms）`,
                      `❌ LLM connection or parse failed (${llmTestResult.latency_ms} ms)`,
                      `❌ LLM 接続または解析に失敗 (${llmTestResult.latency_ms} ms)`,
                    )}
              </div>
              {llmTestResult.error && <div className="break-all">{llmTestResult.error}</div>}
              {llmTestResult.result !== undefined && (
                <pre className="mt-1 p-2 rounded bg-slate-950/80 text-[11px] overflow-x-auto text-slate-200">
                  {JSON.stringify(llmTestResult.result, null, 2)}
                </pre>
              )}
            </div>
          )}
        </div>
      </details>

      <button
        type="submit"
        className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400"
      >
        {tr('儲存 LLM 設定', 'Save LLM Settings', 'LLM 設定を保存')}
      </button>
    </form>
  );
};
