import React, { useEffect, useState } from 'react';
import {
  Bell,
  Bot,
  CalendarClock,
  Copy,
  Download,
  FileSpreadsheet,
  Filter,
  GitMerge,
  Mail,
  Plus,
  RefreshCw,
  Sliders,
  Smartphone,
  Trash2,
  Upload,
} from 'lucide-react';
import { api } from '../api/client';
import type {
  AllSettings,
  CSVProfile,
  Category,
  NotificationChannel,
  ReportData,
  ReportScheduleConfig,
  ReportSettings,
  Rule,
} from '../types';

interface SettingsPageProps {
  settings: AllSettings;
  categories: Category[];
  appVersion?: string;
  onRefreshAll: () => void;
}

type SettingsTab = 'general' | 'rules' | 'llm' | 'email' | 'csv' | 'dedup' | 'reports' | 'notify' | 'ios';

const ALL_EVENTS = [
  { id: 'expense.recorded', label: '記帳成功 (Recorded)' },
  { id: 'event.reconciled', label: '自動對數成功 (Reconciled)' },
  { id: 'event.skipped', label: '略過通知 (Skipped)' },
  { id: 'event.duplicate', label: '重覆攔截 (Duplicate)' },
  { id: 'event.needs_review', label: '待人工確認 (Needs Review)' },
  { id: 'csv.imported', label: 'CSV 匯入完成 (CSV Imported)' },
];

export const SettingsPage: React.FC<SettingsPageProps> = ({
  settings,
  categories,
  appVersion,
  onRefreshAll,
}) => {
  const [tab, setTab] = useState<SettingsTab>('general');
  const [msg, setMsg] = useState('');

  // General
  const [currency, setCurrency] = useState(settings.general.default_currency || 'JPY');
  const [timezone, setTimezone] = useState(settings.general.timezone || 'Asia/Tokyo');
  const [pmInput, setPmInput] = useState((settings.general.payment_methods || []).join(', '));
  const [newCatName, setNewCatName] = useState('');
  const [newCatIcon, setNewCatIcon] = useState('🏷️');
  const [newCatColor, setNewCatColor] = useState('#10b981');
  const [newCatBudget, setNewCatBudget] = useState('');

  // LLM
  const [llm, setLLM] = useState(settings.llm);

  // Dedup
  const [dedup, setDedup] = useState(settings.dedup);

  // Email / IMAP
  const [emailCfg, setEmailCfg] = useState(settings.email);
  const [senderWhitelistText, setSenderWhitelistText] = useState(
    (settings.email?.sender_whitelist || []).join(', '),
  );
  const [subjectKeywordsText, setSubjectKeywordsText] = useState(
    (settings.email?.subject_keywords || []).join(', '),
  );
  const [imapBusy, setImapBusy] = useState(false);

  // CSV Profiles
  const [csvProfiles, setCsvProfiles] = useState<CSVProfile[]>([]);
  const [newCSV, setNewCSV] = useState<Partial<CSVProfile>>({
    name: '',
    encoding: 'auto',
    delimiter: ',',
    skip_rows: 0,
    date_column: '',
    merchant_column: '',
    amount_column: '',
    type_column: '',
    expense_type_values: '',
    currency: 'JPY',
    payment_method: '',
    sign_mode: 'positive_expense',
  });

  // Rules
  const [rules, setRules] = useState<Rule[]>([]);
  const [newRule, setNewRule] = useState<{
    name: string;
    scope: 'push' | 'email' | 'all';
    rule_type: 'keyword_blacklist' | 'app_whitelist' | 'app_blacklist' | 'categorize';
    pattern: string;
    match_type: 'contains' | 'exact' | 'regex';
    category_id: string;
    payment_method: string;
    reason: string;
    priority: number;
  }>({
    name: '',
    scope: 'push',
    rule_type: 'keyword_blacklist',
    pattern: '',
    match_type: 'contains',
    category_id: '',
    payment_method: '',
    reason: '',
    priority: 50,
  });

  // Channels
  const [channels, setChannels] = useState<NotificationChannel[]>([]);
  const [newChannel, setNewChannel] = useState<{
    name: string;
    type: 'telegram' | 'webhook';
    bot_token: string;
    chat_id: string;
    url: string;
    secret: string;
    ignore_rule_skips: boolean;
    interactive_bot: boolean;
    events: string[];
  }>({
    name: '',
    type: 'telegram',
    bot_token: '',
    chat_id: '',
    url: '',
    secret: '',
    ignore_rule_skips: false,
    interactive_bot: true,
    events: ['expense.recorded', 'event.skipped', 'event.needs_review'],
  });

  // Reports
  const defaultSchedule = (time: string, useAI: boolean): ReportScheduleConfig => ({
    enabled: false,
    time,
    day_of_week: 0,
    day_of_month: 1,
    use_ai_summary: useAI,
    channel_ids: [],
  });
  const [reportCfg, setReportCfg] = useState<ReportSettings>(
    settings.reports || {
      daily: defaultSchedule('22:00', false),
      weekly: defaultSchedule('21:00', true),
      monthly: defaultSchedule('09:00', true),
    },
  );
  const [reportPreview, setReportPreview] = useState<ReportData | null>(null);
  const [reportBusy, setReportBusy] = useState(false);

  useEffect(() => {
    setCurrency(settings.general.default_currency || 'JPY');
    setTimezone(settings.general.timezone || 'Asia/Tokyo');
    setPmInput((settings.general.payment_methods || []).join(', '));
    setLLM(settings.llm);
    setDedup(settings.dedup);
    if (settings.email) {
      setEmailCfg(settings.email);
      setSenderWhitelistText((settings.email.sender_whitelist || []).join(', '));
      setSubjectKeywordsText((settings.email.subject_keywords || []).join(', '));
    }
    if (settings.reports) {
      setReportCfg(settings.reports);
    }
  }, [settings]);

  const loadRulesAndChannels = async () => {
    const [r, ch, profs] = await Promise.all([
      api.listRules(),
      api.listChannels(),
      api.listCSVProfiles(),
    ]);
    setRules(r);
    setChannels(ch);
    setCsvProfiles(profs);
  };

  useEffect(() => {
    loadRulesAndChannels();
  }, []);

  const flash = (text: string) => {
    setMsg(text);
    setTimeout(() => setMsg(''), 3500);
  };

  const saveGeneral = async (e: React.FormEvent) => {
    e.preventDefault();
    const payment_methods = pmInput
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
    await api.updateGeneralSettings({
      default_currency: currency.trim().toUpperCase() || 'JPY',
      timezone: timezone.trim() || 'Asia/Tokyo',
      payment_methods,
    });
    onRefreshAll();
    flash('✅ 已儲存一般設定');
  };

  const addCategory = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newCatName.trim()) return;
    await api.createCategory({
      name: newCatName.trim(),
      icon: newCatIcon.trim() || '🏷️',
      color: newCatColor,
      budget_monthly: Number(newCatBudget) || 0,
      sort_order: categories.length + 1,
    });
    setNewCatName('');
    setNewCatBudget('');
    onRefreshAll();
    flash('✅ 已新增分類');
  };

  const editCategoryBudget = async (c: Category) => {
    const val = window.prompt(`設定「${c.name}」每月預算金額（0 代表不設上限）：`, String(c.budget_monthly || 0));
    if (val === null) return;
    const budget = Number(val);
    if (Number.isNaN(budget) || budget < 0) return;
    await api.updateCategory(c.id, { ...c, budget_monthly: budget });
    onRefreshAll();
    flash('✅ 已更新分類預算');
  };

  const removeCategory = async (id: string) => {
    if (!confirm('確定刪除此分類？')) return;
    await api.deleteCategory(id);
    onRefreshAll();
  };

  const saveLLM = async (e: React.FormEvent) => {
    e.preventDefault();
    await api.updateLLMSettings(llm);
    onRefreshAll();
    flash('✅ 已儲存 LLM 設定');
  };

  const saveDedup = async (e: React.FormEvent) => {
    e.preventDefault();
    await api.updateDedupSettings(dedup);
    onRefreshAll();
    flash('✅ 已儲存去重設定');
  };

  const buildEmailPayload = () => ({
    ...emailCfg,
    imap_port: Number(emailCfg.imap_port) || 993,
    poll_interval_minutes: Number(emailCfg.poll_interval_minutes) || 5,
    sender_whitelist: senderWhitelistText
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean),
    subject_keywords: subjectKeywordsText
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean),
  });

  const saveEmail = async (e: React.FormEvent) => {
    e.preventDefault();
    await api.updateEmailSettings(buildEmailPayload());
    onRefreshAll();
    flash('✅ 已儲存 Email / IMAP 設定');
  };

  const testIMAP = async () => {
    setImapBusy(true);
    try {
      await api.testEmailIMAP(buildEmailPayload());
      flash('✅ IMAP 連線及登入成功！');
    } catch (err) {
      flash(`❌ IMAP 連線失敗：${err instanceof Error ? err.message : 'unknown'}`);
    } finally {
      setImapBusy(false);
    }
  };

  const syncIMAPNow = async () => {
    setImapBusy(true);
    try {
      await api.updateEmailSettings(buildEmailPayload());
      const res = await api.syncEmailNow();
      onRefreshAll();
      flash(`✅ 同步完成，處理左 ${res.processed} 封新 Email`);
    } catch (err) {
      flash(`❌ 同步失敗：${err instanceof Error ? err.message : 'unknown'}`);
    } finally {
      setImapBusy(false);
    }
  };

  const addCSVProfile = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newCSV.name?.trim() || !newCSV.date_column?.trim() || !newCSV.amount_column?.trim()) return;
    await api.createCSVProfile(newCSV);
    setNewCSV({
      name: '',
      encoding: 'auto',
      delimiter: ',',
      skip_rows: 0,
      date_column: '',
      merchant_column: '',
      amount_column: '',
      type_column: '',
      expense_type_values: '',
      currency: 'JPY',
      payment_method: '',
      sign_mode: 'positive_expense',
    });
    await loadRulesAndChannels();
    flash('✅ 已新增 CSV Profile');
  };

  const deleteCSVProfile = async (id: string) => {
    if (!confirm('確定刪除此 CSV Profile？')) return;
    await api.deleteCSVProfile(id);
    await loadRulesAndChannels();
  };

  const addRule = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newRule.name.trim() || !newRule.pattern.trim()) return;
    await api.createRule({
      name: newRule.name.trim(),
      scope: newRule.scope,
      rule_type: newRule.rule_type,
      pattern: newRule.pattern.trim(),
      match_type: newRule.match_type,
      priority: Number(newRule.priority) || 50,
      enabled: true,
      action: {
        category_id: newRule.category_id || undefined,
        payment_method: newRule.payment_method || undefined,
        reason: newRule.reason || undefined,
      },
    });
    setNewRule({
      ...newRule,
      name: '',
      pattern: '',
      reason: '',
    });
    await loadRulesAndChannels();
    flash('✅ 已新增規則');
  };

  const toggleRule = async (r: Rule) => {
    await api.updateRule(r.id, { ...r, enabled: !r.enabled });
    await loadRulesAndChannels();
  };

  const deleteRule = async (id: string) => {
    await api.deleteRule(id);
    await loadRulesAndChannels();
  };

  const saveReports = async (e: React.FormEvent) => {
    e.preventDefault();
    await api.updateReportSettings(reportCfg);
    onRefreshAll();
    flash('✅ 已儲存日/週/月報排程設定');
  };

  const handlePreviewReport = async (period: 'daily' | 'weekly' | 'monthly') => {
    setReportBusy(true);
    try {
      const res = await api.previewReport(period, reportCfg[period].use_ai_summary);
      setReportPreview(res);
    } catch (err) {
      flash(`❌ 預覽失敗：${err instanceof Error ? err.message : 'unknown'}`);
    } finally {
      setReportBusy(false);
    }
  };

  const handleSendReportNow = async (period: 'daily' | 'weekly' | 'monthly') => {
    const chIds = reportCfg[period].channel_ids || [];
    if (chIds.length === 0) {
      flash('❌ 請先為呢份報告揀選至少一個通知 Channel');
      return;
    }
    setReportBusy(true);
    try {
      await api.updateReportSettings(reportCfg);
      const res = await api.sendReportNow(period, chIds, reportCfg[period].use_ai_summary);
      setReportPreview(res);
      flash('✅ 報告已發送到指定 Channel！');
    } catch (err) {
      flash(`❌ 發送失敗：${err instanceof Error ? err.message : 'unknown'}`);
    } finally {
      setReportBusy(false);
    }
  };

  const addChannel = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newChannel.name.trim()) return;
    await api.createChannel({
      name: newChannel.name.trim(),
      type: newChannel.type,
      enabled: true,
      events: newChannel.events,
      config: {
        bot_token: newChannel.bot_token.trim() || undefined,
        chat_id: newChannel.chat_id.trim() || undefined,
        url: newChannel.url.trim() || undefined,
        secret: newChannel.secret.trim() || undefined,
        ignore_rule_skips: newChannel.ignore_rule_skips,
        interactive_bot: newChannel.type === 'telegram' ? newChannel.interactive_bot : false,
      },
    });
    setNewChannel({
      ...newChannel,
      name: '',
      bot_token: '',
      chat_id: '',
      url: '',
      secret: '',
    });
    await loadRulesAndChannels();
    flash('✅ 已新增通知 Channel');
  };

  const toggleChannel = async (ch: NotificationChannel) => {
    await api.updateChannel(ch.id, { ...ch, enabled: !ch.enabled });
    await loadRulesAndChannels();
  };

  const testChannel = async (id: string) => {
    try {
      await api.testChannel(id);
      flash('✅ 測試通知已發送！');
    } catch (err) {
      flash(`❌ 發送失敗：${err instanceof Error ? err.message : 'unknown'}`);
    }
  };

  const deleteChannel = async (id: string) => {
    await api.deleteChannel(id);
    await loadRulesAndChannels();
  };

  const handleExport = async () => {
    const data = await api.exportConfig();
    const blob = new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `moneyeasy-config-${new Date().toISOString().slice(0, 10)}.json`;
    a.click();
    URL.revokeObjectURL(url);
  };

  const handleImport = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    try {
      const text = await file.text();
      await api.importConfig(JSON.parse(text));
      onRefreshAll();
      await loadRulesAndChannels();
      flash('✅ 已匯入設定及規則');
    } catch (err) {
      flash(`❌ 匯入失敗：${err instanceof Error ? err.message : 'invalid json'}`);
    }
  };

  const pushEndpoint = `${window.location.origin}/api/v1/ingest/push`;

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <h1 className="text-xl font-bold text-white">系統設定 Settings</h1>
          {appVersion && (
            <span className="text-[11px] font-mono px-2 py-0.5 rounded-full bg-slate-800 text-slate-300 border border-slate-700">
              {appVersion}
            </span>
          )}
        </div>
        {msg && (
          <span className="text-xs px-3 py-1 rounded-full bg-emerald-500/20 text-emerald-300 border border-emerald-500/30">
            {msg}
          </span>
        )}
      </div>

      {/* Sub-navigation */}
      <div className="flex gap-1.5 overflow-x-auto pb-1">
        {[
          { id: 'general', label: '一般 & 分類', icon: Sliders },
          { id: 'rules', label: '過濾 & 分類規則', icon: Filter },
          { id: 'llm', label: 'LLM 設定', icon: Bot },
          { id: 'email', label: 'Email / IMAP', icon: Mail },
          { id: 'csv', label: 'CSV 格式', icon: FileSpreadsheet },
          { id: 'dedup', label: '去重設定', icon: GitMerge },
          { id: 'reports', label: '定時報告 (日/週/月報)', icon: CalendarClock },
          { id: 'notify', label: 'Telegram / Webhook', icon: Bell },
          { id: 'ios', label: 'iOS Shortcut & 備份', icon: Smartphone },
        ].map((item) => {
          const Icon = item.icon;
          const active = tab === item.id;
          return (
            <button
              key={item.id}
              onClick={() => setTab(item.id as SettingsTab)}
              className={`flex items-center gap-1.5 px-3 py-2 rounded-xl text-xs font-medium whitespace-nowrap border transition ${
                active
                  ? 'bg-emerald-500/20 border-emerald-500 text-emerald-300'
                  : 'bg-slate-900 border-slate-800 text-slate-400 hover:text-slate-200'
              }`}
            >
              <Icon className="w-3.5 h-3.5" />
              {item.label}
            </button>
          );
        })}
      </div>

      {/* 1. General & Categories */}
      {tab === 'general' && (
        <div className="space-y-4">
          <form
            onSubmit={saveGeneral}
            className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3"
          >
            <h2 className="text-sm font-semibold text-white">基本參數</h2>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label className="block text-xs text-slate-400 mb-1">預設貨幣</label>
                <input
                  type="text"
                  value={currency}
                  onChange={(e) => setCurrency(e.target.value)}
                  className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                />
              </div>
              <div>
                <label className="block text-xs text-slate-400 mb-1">時區 (IANA Timezone)</label>
                <input
                  type="text"
                  value={timezone}
                  onChange={(e) => setTimezone(e.target.value)}
                  className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                />
              </div>
            </div>
            <div>
              <label className="block text-xs text-slate-400 mb-1">付款方式清單（逗號分隔）</label>
              <input
                type="text"
                value={pmInput}
                onChange={(e) => setPmInput(e.target.value)}
                className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>
            <button
              type="submit"
              className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400"
            >
              儲存基本設定
            </button>
          </form>

          <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
            <h2 className="text-sm font-semibold text-white">支出分類管理</h2>
            <form onSubmit={addCategory} className="flex flex-wrap gap-2">
              <input
                type="text"
                placeholder="Emoji"
                value={newCatIcon}
                onChange={(e) => setNewCatIcon(e.target.value)}
                className="w-16 px-2.5 py-2 rounded-xl bg-slate-950 border border-slate-700 text-center text-sm"
              />
              <input
                type="text"
                placeholder="分類名稱 (e.g. 咖啡)"
                value={newCatName}
                onChange={(e) => setNewCatName(e.target.value)}
                className="flex-1 min-w-36 px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <input
                type="number"
                placeholder="月預算 (可留空)"
                value={newCatBudget}
                onChange={(e) => setNewCatBudget(e.target.value)}
                className="w-32 px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <input
                type="color"
                value={newCatColor}
                onChange={(e) => setNewCatColor(e.target.value)}
                className="w-11 h-9 rounded-xl bg-slate-950 border border-slate-700 p-1"
              />
              <button
                type="submit"
                className="flex items-center gap-1 px-3.5 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs"
              >
                <Plus className="w-4 h-4" /> 新增
              </button>
            </form>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
              {categories.map((c) => (
                <div
                  key={c.id}
                  className="flex items-center justify-between px-3 py-2 rounded-xl bg-slate-950 border border-slate-800"
                >
                  <div className="flex items-center gap-2 min-w-0">
                    <span>{c.icon}</span>
                    <span className="w-2.5 h-2.5 rounded-full shrink-0" style={{ backgroundColor: c.color }} />
                    <span className="text-sm text-slate-200 truncate">{c.name}</span>
                    {c.budget_monthly > 0 && (
                      <span className="text-[11px] text-slate-400">
                        (預算 {c.budget_monthly.toLocaleString()})
                      </span>
                    )}
                  </div>
                  <div className="flex items-center gap-1 shrink-0">
                    <button
                      type="button"
                      onClick={() => editCategoryBudget(c)}
                      className="px-2 py-0.5 rounded text-[11px] bg-slate-800 text-slate-300 hover:text-white"
                    >
                      預算
                    </button>
                    <button
                      onClick={() => removeCategory(c.id)}
                      className="p-1 text-slate-500 hover:text-red-400"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>
              ))}
            </div>
          </div>
        </div>
      )}

      {/* 2. Rules */}
      {tab === 'rules' && (
        <div className="space-y-4">
          <form
            onSubmit={addRule}
            className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3"
          >
            <h2 className="text-sm font-semibold text-white">新增過濾 / 自動分類規則</h2>
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
              <input
                type="text"
                placeholder="規則名稱 (e.g. PayPay 廣告過濾)"
                value={newRule.name}
                onChange={(e) => setNewRule({ ...newRule, name: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <select
                value={newRule.rule_type}
                onChange={(e) =>
                  setNewRule({
                    ...newRule,
                    rule_type: e.target.value as typeof newRule.rule_type,
                  })
                }
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              >
                <option value="keyword_blacklist">關鍵字黑名單 (命中即 Skip)</option>
                <option value="app_whitelist">App 白名單 (只處理命中 App)</option>
                <option value="app_blacklist">App 黑名單 (忽略 App)</option>
                <option value="categorize">自動分類 (匹配商戶/原文)</option>
              </select>
              <div className="flex gap-2">
                <select
                  value={newRule.scope}
                  onChange={(e) =>
                    setNewRule({ ...newRule, scope: e.target.value as typeof newRule.scope })
                  }
                  className="flex-1 px-2.5 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                >
                  <option value="all">全部來源</option>
                  <option value="push">Push</option>
                  <option value="email">Email</option>
                </select>
                <select
                  value={newRule.match_type}
                  onChange={(e) =>
                    setNewRule({
                      ...newRule,
                      match_type: e.target.value as typeof newRule.match_type,
                    })
                  }
                  className="flex-1 px-2.5 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                >
                  <option value="contains">包含 (Contains)</option>
                  <option value="regex">正則 (Regex)</option>
                  <option value="exact">完全一致 (Exact)</option>
                </select>
              </div>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              <input
                type="text"
                placeholder="匹配 Pattern (e.g. クーポン|キャンペーン 或 Starbucks)"
                value={newRule.pattern}
                onChange={(e) => setNewRule({ ...newRule, pattern: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              {newRule.rule_type === 'categorize' ? (
                <select
                  value={newRule.category_id}
                  onChange={(e) => setNewRule({ ...newRule, category_id: e.target.value })}
                  className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                >
                  <option value="">選擇目標分類</option>
                  {categories.map((c) => (
                    <option key={c.id} value={c.id}>
                      {c.icon} {c.name}
                    </option>
                  ))}
                </select>
              ) : (
                <input
                  type="text"
                  placeholder="Skip 原因備註（可留空）"
                  value={newRule.reason}
                  onChange={(e) => setNewRule({ ...newRule, reason: e.target.value })}
                  className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                />
              )}
            </div>

            <button
              type="submit"
              className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs"
            >
              新增規則
            </button>
          </form>

          <div className="rounded-2xl bg-slate-900 border border-slate-800 divide-y divide-slate-800">
            {rules.map((r) => (
              <div key={r.id} className="p-3.5 flex items-center justify-between gap-3">
                <div className="min-w-0 space-y-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-sm font-semibold text-white">{r.name}</span>
                    <span className="px-2 py-0.5 rounded bg-slate-800 text-[11px] text-sky-300">
                      {r.rule_type}
                    </span>
                    <span className="px-2 py-0.5 rounded bg-slate-800 text-[11px] text-slate-400">
                      {r.scope} · {r.match_type}
                    </span>
                  </div>
                  <div className="text-xs text-slate-400 font-mono truncate">{r.pattern}</div>
                </div>
                <div className="flex items-center gap-2 shrink-0">
                  <button
                    onClick={() => toggleRule(r)}
                    className={`px-2.5 py-1 rounded-lg text-xs font-medium ${
                      r.enabled
                        ? 'bg-emerald-500/20 text-emerald-300'
                        : 'bg-slate-800 text-slate-500'
                    }`}
                  >
                    {r.enabled ? '啟用中' : '已停用'}
                  </button>
                  <button
                    onClick={() => deleteRule(r.id)}
                    className="p-1.5 text-slate-500 hover:text-red-400"
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* 3. LLM Settings */}
      {tab === 'llm' && (
        <form
          onSubmit={saveLLM}
          className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3.5"
        >
          <h2 className="text-sm font-semibold text-white">Multi-Provider LLM 設定</h2>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-xs text-slate-400 mb-1">Provider</label>
              <select
                value={llm.provider}
                onChange={(e) =>
                  setLLM({ ...llm, provider: e.target.value as typeof llm.provider })
                }
                className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              >
                <option value="gemini">Google Gemini</option>
                <option value="openai">OpenAI</option>
                <option value="anthropic">Anthropic Claude</option>
                <option value="openai_compatible">OpenAI-Compatible (Ollama / OpenRouter)</option>
              </select>
            </div>
            <div>
              <label className="block text-xs text-slate-400 mb-1">Model 名稱</label>
              <input
                type="text"
                value={llm.model}
                onChange={(e) => setLLM({ ...llm, model: e.target.value })}
                placeholder="gemini-2.5-flash / gpt-4o-mini"
                className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>
            <div>
              <label className="block text-xs text-slate-400 mb-1">API Key（或留空使用環境變數）</label>
              <input
                type="password"
                value={llm.api_key}
                onChange={(e) => setLLM({ ...llm, api_key: e.target.value })}
                className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>
            <div>
              <label className="block text-xs text-slate-400 mb-1">自訂 Base URL（Ollama / Proxy 用）</label>
              <input
                type="text"
                value={llm.base_url}
                onChange={(e) => setLLM({ ...llm, base_url: e.target.value })}
                placeholder="例如 http://ollama:11434/v1"
                className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>
          </div>

          <div>
            <label className="block text-xs text-slate-400 mb-1">
              信心度門檻 (Confidence Threshold: {llm.confidence_threshold.toFixed(2)}) — 低於此值會入 Needs Review
            </label>
            <input
              type="range"
              min="0.1"
              max="0.95"
              step="0.05"
              value={llm.confidence_threshold}
              onChange={(e) =>
                setLLM({ ...llm, confidence_threshold: Number(e.target.value) })
              }
              className="w-full accent-emerald-500"
            />
          </div>

          <div>
            <label className="block text-xs text-slate-400 mb-1">自訂 Prompt 額外指令（Custom Instructions）</label>
            <textarea
              rows={4}
              value={llm.custom_instructions}
              onChange={(e) => setLLM({ ...llm, custom_instructions: e.target.value })}
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
            />
          </div>

          <button
            type="submit"
            className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400"
          >
            儲存 LLM 設定
          </button>
        </form>
      )}

      {/* Email / IMAP */}
      {tab === 'email' && emailCfg && (
        <div className="space-y-4">
          <form
            onSubmit={saveEmail}
            className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3"
          >
            <div className="flex items-center justify-between">
              <h2 className="text-sm font-semibold text-white">內建 IMAP 自動收信設定</h2>
              <label className="flex items-center gap-2 text-xs text-emerald-300 font-medium">
                <input
                  type="checkbox"
                  checked={emailCfg.imap_enabled}
                  onChange={(e) => setEmailCfg({ ...emailCfg, imap_enabled: e.target.checked })}
                />
                啟用背景自動輪詢
              </label>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
              <div className="sm:col-span-2">
                <label className="block text-xs text-slate-400 mb-1">IMAP Host</label>
                <input
                  type="text"
                  value={emailCfg.imap_host}
                  onChange={(e) => setEmailCfg({ ...emailCfg, imap_host: e.target.value })}
                  className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                />
              </div>
              <div>
                <label className="block text-xs text-slate-400 mb-1">Port (TLS)</label>
                <input
                  type="number"
                  value={emailCfg.imap_port}
                  onChange={(e) => setEmailCfg({ ...emailCfg, imap_port: Number(e.target.value) })}
                  className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                />
              </div>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              <div>
                <label className="block text-xs text-slate-400 mb-1">Email 帳號</label>
                <input
                  type="text"
                  placeholder="yourname@gmail.com"
                  value={emailCfg.imap_username}
                  onChange={(e) => setEmailCfg({ ...emailCfg, imap_username: e.target.value })}
                  className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                />
              </div>
              <div>
                <label className="block text-xs text-slate-400 mb-1">應用程式密碼 (App Password)</label>
                <input
                  type="password"
                  placeholder="留空可使用 IMAP_PASSWORD 環境變數"
                  value={emailCfg.imap_password}
                  onChange={(e) => setEmailCfg({ ...emailCfg, imap_password: e.target.value })}
                  className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                />
              </div>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              <div>
                <label className="block text-xs text-slate-400 mb-1">資料夾 / Gmail Label</label>
                <input
                  type="text"
                  value={emailCfg.imap_folder}
                  onChange={(e) => setEmailCfg({ ...emailCfg, imap_folder: e.target.value })}
                  className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                />
              </div>
              <div>
                <label className="block text-xs text-slate-400 mb-1">輪詢間隔（分鐘）</label>
                <input
                  type="number"
                  min={1}
                  value={emailCfg.poll_interval_minutes}
                  onChange={(e) =>
                    setEmailCfg({ ...emailCfg, poll_interval_minutes: Number(e.target.value) })
                  }
                  className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                />
              </div>
            </div>

            <div>
              <label className="block text-xs text-slate-400 mb-1">
                寄件人白名單（逗號分隔，留空＝全部允許）
              </label>
              <input
                type="text"
                placeholder="paypay, smbc-card, rakuten-card, amazon"
                value={senderWhitelistText}
                onChange={(e) => setSenderWhitelistText(e.target.value)}
                className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>

            <div>
              <label className="block text-xs text-slate-400 mb-1">
                主旨關鍵字過濾（逗號分隔，留空＝不限主旨）
              </label>
              <input
                type="text"
                placeholder="利用のお知らせ, お支払い, receipt"
                value={subjectKeywordsText}
                onChange={(e) => setSubjectKeywordsText(e.target.value)}
                className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>

            {emailCfg.last_sync_at && (
              <div className="text-xs text-slate-400">
                上次同步：{new Date(emailCfg.last_sync_at).toLocaleString('zh-HK')} (UID:{' '}
                {emailCfg.last_uid})
                {emailCfg.last_error && (
                  <span className="text-red-400 ml-2">錯誤：{emailCfg.last_error}</span>
                )}
              </div>
            )}

            <div className="flex flex-wrap gap-2 pt-1">
              <button
                type="submit"
                className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs"
              >
                儲存 Email 設定
              </button>
              <button
                type="button"
                disabled={imapBusy}
                onClick={testIMAP}
                className="px-3.5 py-2 rounded-xl bg-slate-800 text-sky-300 text-xs font-medium disabled:opacity-50"
              >
                測試連線
              </button>
              <button
                type="button"
                disabled={imapBusy}
                onClick={syncIMAPNow}
                className="px-3.5 py-2 rounded-xl bg-sky-500/20 text-sky-300 text-xs font-medium disabled:opacity-50"
              >
                {imapBusy ? '同步中...' : '立即拉取 Email'}
              </button>
            </div>
          </form>

          <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-2 text-xs text-slate-300">
            <div className="font-semibold text-white">或用 Inbound Webhook (`POST /api/v1/ingest/email`)</div>
            <div className="text-slate-400">
              唔想用 IMAP 密碼的話，可以用 Gmail Apps Script 或 Cloudflare Email Worker 將新信件 POST 到：
              <code className="block mt-1 p-2 rounded-lg bg-slate-950 text-emerald-300 font-mono">
                {window.location.origin}/api/v1/ingest/email
              </code>
            </div>
          </div>
        </div>
      )}

      {/* CSV Profiles */}
      {tab === 'csv' && (
        <div className="space-y-4">
          <form
            onSubmit={addCSVProfile}
            className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3"
          >
            <h2 className="text-sm font-semibold text-white">新增自訂 CSV 格式 (Profile)</h2>
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
              <input
                type="text"
                placeholder="格式名稱 (e.g. Amex JP)"
                value={newCSV.name || ''}
                onChange={(e) => setNewCSV({ ...newCSV, name: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <select
                value={newCSV.encoding || 'auto'}
                onChange={(e) =>
                  setNewCSV({ ...newCSV, encoding: e.target.value as CSVProfile['encoding'] })
                }
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              >
                <option value="auto">編碼自動偵測 (UTF-8 / Shift-JIS)</option>
                <option value="utf-8">UTF-8</option>
                <option value="shift-jis">Shift-JIS (日本銀行常用)</option>
              </select>
              <select
                value={newCSV.sign_mode || 'positive_expense'}
                onChange={(e) =>
                  setNewCSV({ ...newCSV, sign_mode: e.target.value as CSVProfile['sign_mode'] })
                }
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              >
                <option value="positive_expense">正數代表支出</option>
                <option value="negative_expense">負數代表支出</option>
              </select>
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
              <input
                type="text"
                placeholder="日期欄名或索引 (e.g. 利用日 或 0)"
                value={newCSV.date_column || ''}
                onChange={(e) => setNewCSV({ ...newCSV, date_column: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <input
                type="text"
                placeholder="商戶欄名或索引 (e.g. 取引先 或 1)"
                value={newCSV.merchant_column || ''}
                onChange={(e) => setNewCSV({ ...newCSV, merchant_column: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <input
                type="text"
                placeholder="金額欄名或索引 (e.g. 利用金額 或 2)"
                value={newCSV.amount_column || ''}
                onChange={(e) => setNewCSV({ ...newCSV, amount_column: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-4 gap-2.5">
              <input
                type="text"
                placeholder="類型欄名 (可留空)"
                value={newCSV.type_column || ''}
                onChange={(e) => setNewCSV({ ...newCSV, type_column: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <input
                type="text"
                placeholder="有效支出類型 (e.g. 支払い)"
                value={newCSV.expense_type_values || ''}
                onChange={(e) => setNewCSV({ ...newCSV, expense_type_values: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <input
                type="text"
                placeholder="付款方式 (e.g. Amex)"
                value={newCSV.payment_method || ''}
                onChange={(e) => setNewCSV({ ...newCSV, payment_method: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <input
                type="number"
                min={0}
                placeholder="跳過開頭行數"
                value={newCSV.skip_rows || 0}
                onChange={(e) => setNewCSV({ ...newCSV, skip_rows: Number(e.target.value) })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>
            <button
              type="submit"
              className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs"
            >
              新增 CSV Profile
            </button>
          </form>

          <div className="rounded-2xl bg-slate-900 border border-slate-800 divide-y divide-slate-800">
            {csvProfiles.map((p) => (
              <div key={p.id} className="p-3.5 flex items-center justify-between gap-2">
                <div className="min-w-0">
                  <div className="text-sm font-semibold text-white">{p.name}</div>
                  <div className="text-xs text-slate-400 mt-0.5">
                    日期: {p.date_column} · 商戶: {p.merchant_column} · 金額: {p.amount_column} ·{' '}
                    {p.encoding} · {p.payment_method || p.currency}
                  </div>
                </div>
                <button
                  onClick={() => deleteCSVProfile(p.id)}
                  className="p-1.5 text-slate-500 hover:text-red-400"
                >
                  <Trash2 className="w-4 h-4" />
                </button>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* 4. Dedup */}
      {tab === 'dedup' && (
        <form
          onSubmit={saveDedup}
          className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3.5"
        >
          <h2 className="text-sm font-semibold text-white">重覆消費偵測參數</h2>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-xs text-slate-400 mb-1">Push / Email 去重時間窗（分鐘）</label>
              <input
                type="number"
                min={1}
                value={dedup.push_email_window_minutes}
                onChange={(e) =>
                  setDedup({ ...dedup, push_email_window_minutes: Number(e.target.value) })
                }
                className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>
            <div>
              <label className="block text-xs text-slate-400 mb-1">CSV 對數日期容差（日）</label>
              <input
                type="number"
                min={0}
                value={dedup.csv_window_days}
                onChange={(e) => setDedup({ ...dedup, csv_window_days: Number(e.target.value) })}
                className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>
          </div>
          <label className="flex items-center gap-2 text-sm text-slate-300">
            <input
              type="checkbox"
              checked={dedup.enable_fuzzy_merchant}
              onChange={(e) => setDedup({ ...dedup, enable_fuzzy_merchant: e.target.checked })}
            />
            啟用同金額同貨幣時間窗內自動判定重覆
          </label>
          <button
            type="submit"
            className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs"
          >
            儲存去重設定
          </button>
        </form>
      )}

      {/* Reports */}
      {tab === 'reports' && (
        <div className="space-y-4">
          <form onSubmit={saveReports} className="space-y-4">
            {(
              [
                { key: 'daily', title: '📅 日報 (Daily Report)', desc: '每日定時總結當日支出同對比昨日' },
                { key: 'weekly', title: '📆 週報 (Weekly Report)', desc: '每週特定日子總結過去 7 日支出趨勢' },
                { key: 'monthly', title: '📊 月報 (Monthly Report + AI 點評)', desc: '每月總結上月/本月消費、預算比例及常用商戶' },
              ] as const
            ).map(({ key, title, desc }) => {
              const cfg = reportCfg[key];
              const updateCfg = (patch: Partial<ReportScheduleConfig>) =>
                setReportCfg({ ...reportCfg, [key]: { ...cfg, ...patch } });
              return (
                <div
                  key={key}
                  className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div>
                      <div className="text-sm font-semibold text-white">{title}</div>
                      <div className="text-xs text-slate-400">{desc}</div>
                    </div>
                    <label className="flex items-center gap-2 text-xs font-medium text-emerald-300">
                      <input
                        type="checkbox"
                        checked={cfg.enabled}
                        onChange={(e) => updateCfg({ enabled: e.target.checked })}
                      />
                      啟用自動發送
                    </label>
                  </div>

                  <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
                    <div>
                      <label className="block text-xs text-slate-400 mb-1">發送時間</label>
                      <input
                        type="time"
                        value={cfg.time || '22:00'}
                        onChange={(e) => updateCfg({ time: e.target.value })}
                        className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                      />
                    </div>
                    {key === 'weekly' && (
                      <div>
                        <label className="block text-xs text-slate-400 mb-1">星期幾</label>
                        <select
                          value={cfg.day_of_week}
                          onChange={(e) => updateCfg({ day_of_week: Number(e.target.value) })}
                          className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                        >
                          <option value={0}>星期日</option>
                          <option value={1}>星期一</option>
                          <option value={2}>星期二</option>
                          <option value={3}>星期三</option>
                          <option value={4}>星期四</option>
                          <option value={5}>星期五</option>
                          <option value={6}>星期六</option>
                        </select>
                      </div>
                    )}
                    {key === 'monthly' && (
                      <div>
                        <label className="block text-xs text-slate-400 mb-1">每月幾號 (1-28)</label>
                        <input
                          type="number"
                          min={1}
                          max={28}
                          value={cfg.day_of_month || 1}
                          onChange={(e) => updateCfg({ day_of_month: Number(e.target.value) })}
                          className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                        />
                      </div>
                    )}
                    <div className="flex items-end pb-2">
                      <label className="flex items-center gap-2 text-xs text-slate-300">
                        <input
                          type="checkbox"
                          checked={cfg.use_ai_summary}
                          onChange={(e) => updateCfg({ use_ai_summary: e.target.checked })}
                        />
                        加入 AI 消費點評
                      </label>
                    </div>
                  </div>

                  {/* Per-report Channel Picker */}
                  <div>
                    <div className="text-xs text-slate-400 mb-1.5">選擇發送到邊個 Channel（Telegram / Webhook）：</div>
                    {channels.length === 0 ? (
                      <div className="text-xs text-amber-300">
                        尚未設定任何通知 Channel，請先去「Telegram / Webhook」分頁新增。
                      </div>
                    ) : (
                      <div className="flex flex-wrap gap-2">
                        {channels.map((ch) => {
                          const selected = (cfg.channel_ids || []).includes(ch.id);
                          return (
                            <label
                              key={ch.id}
                              className={`flex items-center gap-1.5 px-3 py-1.5 rounded-xl border text-xs cursor-pointer transition ${
                                selected
                                  ? 'bg-emerald-500/20 border-emerald-500 text-emerald-300'
                                  : 'bg-slate-950 border-slate-800 text-slate-400'
                              }`}
                            >
                              <input
                                type="checkbox"
                                checked={selected}
                                onChange={(e) => {
                                  const prev = cfg.channel_ids || [];
                                  const next = e.target.checked
                                    ? [...prev, ch.id]
                                    : prev.filter((x) => x !== ch.id);
                                  updateCfg({ channel_ids: next });
                                }}
                              />
                              <span>
                                {ch.name} ({ch.type})
                              </span>
                            </label>
                          );
                        })}
                      </div>
                    )}
                  </div>

                  <div className="flex flex-wrap gap-2 pt-1">
                    <button
                      type="button"
                      disabled={reportBusy}
                      onClick={() => handlePreviewReport(key)}
                      className="px-3 py-1.5 rounded-xl bg-slate-800 text-slate-200 hover:bg-slate-700 text-xs font-medium"
                    >
                      預覽報告
                    </button>
                    <button
                      type="button"
                      disabled={reportBusy}
                      onClick={() => handleSendReportNow(key)}
                      className="px-3 py-1.5 rounded-xl bg-sky-500/20 text-sky-300 hover:bg-sky-500/30 text-xs font-medium"
                    >
                      立即發送
                    </button>
                  </div>
                </div>
              );
            })}

            <button
              type="submit"
              className="px-5 py-2.5 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-sm hover:bg-emerald-400"
            >
              儲存所有報告排程設定
            </button>
          </form>

          {reportPreview && (
            <div className="p-4 rounded-2xl bg-slate-900 border border-emerald-500/30 space-y-2">
              <div className="text-sm font-bold text-emerald-300">{reportPreview.title}</div>
              <pre className="text-xs text-slate-200 whitespace-pre-wrap font-sans leading-relaxed">
                {reportPreview.message}
              </pre>
            </div>
          )}
        </div>
      )}

      {/* 5. Notifications */}
      {tab === 'notify' && (
        <div className="space-y-4">
          <form
            onSubmit={addChannel}
            className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3"
          >
            <h2 className="text-sm font-semibold text-white">新增通知 Channel (Telegram / Webhook)</h2>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              <input
                type="text"
                placeholder="名稱 (e.g. 我嘅 Telegram)"
                value={newChannel.name}
                onChange={(e) => setNewChannel({ ...newChannel, name: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <select
                value={newChannel.type}
                onChange={(e) =>
                  setNewChannel({
                    ...newChannel,
                    type: e.target.value as 'telegram' | 'webhook',
                  })
                }
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              >
                <option value="telegram">Telegram Bot</option>
                <option value="webhook">自訂 Webhook (POST JSON)</option>
              </select>
            </div>

            {newChannel.type === 'telegram' ? (
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                <input
                  type="text"
                  placeholder="Bot Token (from @BotFather)"
                  value={newChannel.bot_token}
                  onChange={(e) => setNewChannel({ ...newChannel, bot_token: e.target.value })}
                  className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                />
                <input
                  type="text"
                  placeholder="Chat ID (e.g. 123456789)"
                  value={newChannel.chat_id}
                  onChange={(e) => setNewChannel({ ...newChannel, chat_id: e.target.value })}
                  className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                />
              </div>
            ) : (
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                <input
                  type="url"
                  placeholder="Webhook URL (https://...)"
                  value={newChannel.url}
                  onChange={(e) => setNewChannel({ ...newChannel, url: e.target.value })}
                  className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                />
                <input
                  type="text"
                  placeholder="Secret Header (X-MoneyEasy-Secret, 可留空)"
                  value={newChannel.secret}
                  onChange={(e) => setNewChannel({ ...newChannel, secret: e.target.value })}
                  className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                />
              </div>
            )}

            <div className="flex flex-wrap gap-3 pt-1">
              {ALL_EVENTS.map((ev) => {
                const checked = newChannel.events.includes(ev.id);
                return (
                  <label key={ev.id} className="flex items-center gap-1.5 text-xs text-slate-300">
                    <input
                      type="checkbox"
                      checked={checked}
                      onChange={(e) => {
                        const next = e.target.checked
                          ? [...newChannel.events, ev.id]
                          : newChannel.events.filter((x) => x !== ev.id);
                        setNewChannel({ ...newChannel, events: next });
                      }}
                    />
                    {ev.label}
                  </label>
                );
              })}
            </div>

            <label className="flex items-center gap-2 text-xs text-slate-400">
              <input
                type="checkbox"
                checked={newChannel.ignore_rule_skips}
                onChange={(e) =>
                  setNewChannel({ ...newChannel, ignore_rule_skips: e.target.checked })
                }
              />
              黑名單規則自動 Skip 靜音（只通知 LLM Skip，避免廣告推播洗版）
            </label>

            {newChannel.type === 'telegram' && (
              <label className="flex items-center gap-2 text-xs text-emerald-300">
                <input
                  type="checkbox"
                  checked={newChannel.interactive_bot}
                  onChange={(e) =>
                    setNewChannel({ ...newChannel, interactive_bot: e.target.checked })
                  }
                />
                啟用雙向互動 Bot（通知附帶「改分類 / 刪除 / 補記」按鈕，且可直接傳訊息記數及查 /today /week /month）
              </label>
            )}

            <button
              type="submit"
              className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs"
            >
              新增通知 Channel
            </button>
          </form>

          <div className="space-y-2.5">
            {channels.map((ch) => (
              <div
                key={ch.id}
                className="p-3.5 rounded-2xl bg-slate-900 border border-slate-800 flex flex-wrap items-center justify-between gap-2"
              >
                <div>
                  <div className="flex items-center gap-2">
                    <span className="text-sm font-semibold text-white">{ch.name}</span>
                    <span className="px-2 py-0.5 rounded bg-slate-800 text-[11px] uppercase text-sky-300">
                      {ch.type}
                    </span>
                  </div>
                  <div className="text-xs text-slate-400 mt-1">
                    訂閱：{ch.events.join(', ')}
                    {ch.config.ignore_rule_skips ? ' · 黑名單 Skip 靜音' : ''}
                    {ch.type === 'telegram' && ch.config.interactive_bot ? ' · 🤖 雙向互動 Bot' : ''}
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    onClick={() => testChannel(ch.id)}
                    className="px-2.5 py-1 rounded-lg bg-sky-500/20 text-sky-300 text-xs font-medium"
                  >
                    測試發送
                  </button>
                  <button
                    onClick={() => toggleChannel(ch)}
                    className={`px-2.5 py-1 rounded-lg text-xs font-medium ${
                      ch.enabled
                        ? 'bg-emerald-500/20 text-emerald-300'
                        : 'bg-slate-800 text-slate-500'
                    }`}
                  >
                    {ch.enabled ? '啟用' : '停用'}
                  </button>
                  <button
                    onClick={() => deleteChannel(ch.id)}
                    className="p-1.5 text-slate-500 hover:text-red-400"
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* 6. iOS Shortcut & Backup */}
      {tab === 'ios' && (
        <div className="space-y-4">
          <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
            <h2 className="text-sm font-semibold text-white">iOS Shortcut / Push Endpoint 設定</h2>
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
                    navigator.clipboard.writeText(pushEndpoint);
                    flash('已複製 Endpoint URL');
                  }}
                  className="px-3 py-2 rounded-xl bg-slate-800 text-slate-200 text-xs flex items-center gap-1"
                >
                  <Copy className="w-3.5 h-3.5" /> 複製
                </button>
              </div>
            </div>

            <div>
              <label className="block text-xs text-slate-400 mb-1">Ingest API Key (`X-API-Key`)</label>
              <div className="flex gap-2">
                <input
                  readOnly
                  value={settings.security.api_key}
                  className="flex-1 px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs font-mono text-amber-300"
                />
                <button
                  onClick={() => {
                    navigator.clipboard.writeText(settings.security.api_key);
                    flash('已複製 API Key');
                  }}
                  className="px-3 py-2 rounded-xl bg-slate-800 text-slate-200 text-xs flex items-center gap-1"
                >
                  <Copy className="w-3.5 h-3.5" /> 複製
                </button>
                <button
                  onClick={async () => {
                    if (!confirm('重新產生 API Key 會令舊 Shortcut 失效，確定？')) return;
                    await api.rotateAPIKey();
                    onRefreshAll();
                    flash('已更新 API Key');
                  }}
                  className="px-3 py-2 rounded-xl bg-amber-500/20 text-amber-300 text-xs flex items-center gap-1"
                >
                  <RefreshCw className="w-3.5 h-3.5" /> 重設
                </button>
              </div>
            </div>

            <div className="p-3 rounded-xl bg-slate-950 border border-slate-800 text-xs text-slate-300 space-y-1.5">
              <div className="font-semibold text-white">iOS 捷徑（Shortcut）設定步驟：</div>
              <ol className="list-decimal list-inside space-y-1 text-slate-400">
                <li>新增動作「取得 URL 的內容 (Get Contents of URL)」。</li>
                <li>URL 貼上上面個 Endpoint，方法揀 <code className="text-emerald-300">POST</code>。</li>
                <li>標頭 (Headers) 加 <code className="text-emerald-300">X-API-Key</code> = 上面嘅 API Key。</li>
                <li>要求內文揀 JSON（加 <code className="text-emerald-300">app</code>、<code className="text-emerald-300">title</code>、<code className="text-emerald-300">body</code>），或直接傳純文字 <code className="text-emerald-300">text</code> 都得。</li>
              </ol>
            </div>
          </div>

          <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
            <h2 className="text-sm font-semibold text-white">設定及規則備份 (Export / Import JSON)</h2>
            <div className="flex flex-wrap gap-2">
              <button
                onClick={handleExport}
                className="flex items-center gap-1.5 px-4 py-2 rounded-xl bg-slate-800 hover:bg-slate-700 text-xs font-medium text-white"
              >
                <Download className="w-4 h-4" /> 匯出所有設定 JSON
              </button>
              <label className="flex items-center gap-1.5 px-4 py-2 rounded-xl bg-emerald-500/20 hover:bg-emerald-500/30 text-xs font-medium text-emerald-300 cursor-pointer">
                <Upload className="w-4 h-4" /> 匯入設定 JSON
                <input type="file" accept="application/json" onChange={handleImport} className="hidden" />
              </label>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
