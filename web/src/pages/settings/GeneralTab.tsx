import React, { useEffect, useState } from 'react';
import { ChevronDown, Globe } from 'lucide-react';
import { api } from '../../api/client';
import { LOCALE_OPTIONS, type Locale, useI18n } from '../../i18n';
import type { RegionPreset } from '../../types';
import type { SettingsTabProps } from './types';

export const GeneralTab: React.FC<SettingsTabProps> = ({ settings, flash, onRefreshAll }) => {
  const { lang, setLang, t, tr } = useI18n();
  const [currency, setCurrency] = useState(settings.general.default_currency || 'USD');
  const [timezone, setTimezone] = useState(settings.general.timezone || 'UTC');
  const [presets, setPresets] = useState<RegionPreset[]>([]);
  const [applyingPreset, setApplyingPreset] = useState<string | null>(null);
  const [pmInput, setPmInput] = useState((settings.general.payment_methods || []).join(', '));
  const [billingStartDay, setBillingStartDay] = useState(String(settings.general.billing_cycle_start_day || 1));
  const [monthlyBudget, setMonthlyBudget] = useState(String(settings.general.monthly_budget || 0));
  const [budgetAlertThreshold, setBudgetAlertThreshold] = useState(
    String(settings.general.budget_alert_threshold ?? 80),
  );
  const [commonTagsInput, setCommonTagsInput] = useState((settings.general.common_tags || []).join(', '));

  useEffect(() => {
    setCurrency(settings.general.default_currency || 'USD');
    setTimezone(settings.general.timezone || 'UTC');
    setPmInput((settings.general.payment_methods || []).join(', '));
    setBillingStartDay(String(settings.general.billing_cycle_start_day || 1));
    setMonthlyBudget(String(settings.general.monthly_budget || 0));
    setBudgetAlertThreshold(String(settings.general.budget_alert_threshold ?? 80));
    setCommonTagsInput((settings.general.common_tags || []).join(', '));
  }, [settings.general]);

  useEffect(() => {
    api.listRegionPresets().then(setPresets).catch(() => {});
  }, []);

  const applyPreset = async (preset: RegionPreset) => {
    setApplyingPreset(preset.id);
    try {
      await api.applyRegionPreset(preset.id, true);
      onRefreshAll();
      flash(tr(`✅ 已套用「${preset.name}」預設包（貨幣・時區・付款方式・CSV 格式）`, `✅ Applied "${preset.name}" preset`, `✅ 「${preset.name}」プリセットを適用しました`));
    } catch (err) {
      flash(`${tr('❌ 套用失敗：', '❌ Failed to apply: ', '❌ 適用に失敗: ')}${(err as Error).message}`);
    } finally {
      setApplyingPreset(null);
    }
  };

  const saveGeneral = async (e: React.FormEvent) => {
    e.preventDefault();
    const payment_methods = pmInput.split(',').map((s) => s.trim()).filter(Boolean);
    const common_tags = commonTagsInput.split(',').map((s) => s.trim()).filter(Boolean);
    const parsedDay = Math.min(28, Math.max(1, Number(billingStartDay) || 1));
    const parsedBudget = Math.max(0, Number(monthlyBudget) || 0);
    const parsedThreshold = Math.min(100, Math.max(0, Number(budgetAlertThreshold) || 0));
    await api.updateGeneralSettings({
      default_currency: currency.trim().toUpperCase() || 'USD',
      timezone: timezone.trim() || 'UTC',
      payment_methods,
      billing_cycle_start_day: parsedDay,
      monthly_budget: parsedBudget,
      budget_alert_threshold: parsedThreshold,
      common_tags,
    });
    onRefreshAll();
    flash(tr('✅ 已儲存一般設定', '✅ General settings saved', '✅ 基本設定を保存しました'));
  };

  return (
    <div className="space-y-4">
      {presets.length > 0 && (
        <details className="group p-4 rounded-2xl bg-slate-900 border border-slate-800">
          <summary className="cursor-pointer list-none flex items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <Globe className="w-4 h-4 text-emerald-400" />
              <h2 className="text-sm font-semibold text-white">{tr('地區預設包 (Region Presets)', 'Region Presets', '地域プリセット')}</h2>
            </div>
            <div className="flex items-center gap-1.5 text-[11px] text-slate-400">
              <span>{tr('一鍵切換貨幣 / 時區 / 付款方式', 'One-click currency / timezone / payment methods', '通貨・タイムゾーン・支払方法を一括設定')}</span>
              <ChevronDown className="w-4 h-4 transition-transform group-open:rotate-180" />
            </div>
          </summary>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5 mt-3">
            {presets.map((p) => {
              const isCurrent =
                currency.toUpperCase() === p.default_currency &&
                timezone === p.timezone;
              return (
                <div
                  key={p.id}
                  className={`p-3 rounded-xl border flex items-center justify-between gap-3 ${
                    isCurrent
                      ? 'bg-emerald-500/10 border-emerald-500/40'
                      : 'bg-slate-950/70 border-slate-800'
                  }`}
                >
                  <div className="min-w-0">
                    <div className="text-sm font-semibold text-white">{p.name}</div>
                    <div className="text-[11px] text-slate-400 truncate mt-0.5">{p.description}</div>
                  </div>
                  <button
                    type="button"
                    disabled={applyingPreset === p.id}
                    onClick={() => applyPreset(p)}
                    className="shrink-0 px-3 py-1.5 rounded-lg bg-emerald-500/20 border border-emerald-500/30 text-emerald-300 text-xs font-semibold hover:bg-emerald-500/30 disabled:opacity-50"
                  >
                    {applyingPreset === p.id ? tr('套用中...', 'Applying...', '適用中...') : tr('一鍵套用', 'Apply', '適用')}
                  </button>
                </div>
              );
            })}
          </div>
        </details>
      )}

      <form
        onSubmit={saveGeneral}
        className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3"
      >
        <h2 className="text-sm font-semibold text-white">{tr('基本參數', 'General Settings', '基本設定')}</h2>
        <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
          <div>
            <label className="block text-xs text-slate-400 mb-1">{t('settings.language')}</label>
            <select
              value={lang}
              onChange={(e) => setLang(e.target.value as Locale)}
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
            >
              {LOCALE_OPTIONS.map((opt) => (
                <option key={opt.id} value={opt.id}>
                  {opt.label}
                </option>
              ))}
            </select>
          </div>
          <div>
            <label className="block text-xs text-slate-400 mb-1">{tr('預設貨幣', 'Default Currency', 'デフォルト通貨')}</label>
            <input
              type="text"
              value={currency}
              onChange={(e) => setCurrency(e.target.value)}
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
            />
          </div>
          <div>
            <label className="block text-xs text-slate-400 mb-1">{tr('時區 (IANA Timezone)', 'Timezone (IANA)', 'タイムゾーン (IANA)')}</label>
            <input
              type="text"
              value={timezone}
              onChange={(e) => setTimezone(e.target.value)}
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
            />
          </div>
        </div>
        <div>
          <label className="block text-xs text-slate-400 mb-1">{tr('付款方式清單（逗號分隔）', 'Payment Methods (comma-separated)', '支払方法リスト（カンマ区切り）')}</label>
          <input
            type="text"
            value={pmInput}
            onChange={(e) => setPmInput(e.target.value)}
            className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
        </div>
        <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
          <div>
            <label className="block text-xs text-slate-400 mb-1">
              {tr('月結日起始日 (1–28)', 'Billing Cycle Start Day (1–28)', '締め日・集計開始日 (1–28)')}
            </label>
            <input
              type="number"
              min={1}
              max={28}
              value={billingStartDay}
              onChange={(e) => setBillingStartDay(e.target.value)}
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
            />
          </div>
          <div>
            <label className="block text-xs text-slate-400 mb-1">
              {tr('全月總預算 (0 = 不限)', 'Monthly Total Budget (0 = None)', '月間総予算 (0 = 上限なし)')}
            </label>
            <input
              type="number"
              min={0}
              step="any"
              value={monthlyBudget}
              onChange={(e) => setMonthlyBudget(e.target.value)}
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
            />
          </div>
          <div>
            <label className="block text-xs text-slate-400 mb-1">
              {tr('預算警戒線 (%)', 'Budget Alert Threshold (%)', '予算アラート閾値 (%)')}
            </label>
            <input
              type="number"
              min={0}
              max={100}
              value={budgetAlertThreshold}
              onChange={(e) => setBudgetAlertThreshold(e.target.value)}
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
            />
          </div>
        </div>
        <div>
          <label className="block text-xs text-slate-400 mb-1">
            {tr('常用標籤清單（逗號分隔，記帳時可一鍵點選）', 'Common Tags (comma-separated, 1-click in Quick Add)', 'よく使うタグ（カンマ区切り・ワンクリック選択）')}
          </label>
          <input
            type="text"
            placeholder="fixed, travel, work, split"
            value={commonTagsInput}
            onChange={(e) => setCommonTagsInput(e.target.value)}
            className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
        </div>
        <button
          type="submit"
          className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400 transition"
        >
          {tr('儲存基本設定', 'Save General Settings', '基本設定を保存')}
        </button>
      </form>
    </div>
  );
};
