import React, { useEffect, useState } from 'react';
import {
  Bell,
  Bot,
  CalendarClock,
  ChevronDown,
  Copy,
  Download,
  FileSpreadsheet,
  Filter,
  GitMerge,
  Globe,
  HardDrive,
  Mail,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  Repeat,
  RotateCcw,
  Sliders,
  Smartphone,
  Sparkles,
  Tags,
  Trash2,
  Upload,
} from 'lucide-react';
import { api } from '../api/client';
import { LOCALE_OPTIONS, type Locale, useI18n } from '../i18n';
import type {
  AllSettings,
  CSVProfile,
  Category,
  ChannelConfig,
  LLMProviderMeta,
  NotificationChannel,
  NotificationTargetMeta,
  RecurringRule,
  RegionPreset,
  ReportData,
  ReportScheduleConfig,
  ReportSettings,
  Rule,
  TxType,
} from '../types';

interface SettingsPageProps {
  settings: AllSettings;
  categories: Category[];
  appVersion?: string;
  onRefreshAll: () => void;
}

type SettingsTab =
  | 'general'
  | 'categories'
  | 'recurring'
  | 'push'
  | 'email'
  | 'csv'
  | 'rules'
  | 'dedup'
  | 'llm'
  | 'prompts'
  | 'notify'
  | 'reports'
  | 'backup';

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
  const { lang, setLang, t } = useI18n();
  const [tab, setTab] = useState<SettingsTab>('general');
  const [msg, setMsg] = useState('');

  // General
  const [currency, setCurrency] = useState(settings.general.default_currency || 'USD');
  const [timezone, setTimezone] = useState(settings.general.timezone || 'UTC');
  const [presets, setPresets] = useState<RegionPreset[]>([]);
  const [applyingPreset, setApplyingPreset] = useState<string | null>(null);
  const [pmInput, setPmInput] = useState((settings.general.payment_methods || []).join(', '));
  const [newCatName, setNewCatName] = useState('');
  const [newCatIcon, setNewCatIcon] = useState('🏷️');
  const [newCatColor, setNewCatColor] = useState('#10b981');
  const [newCatBudget, setNewCatBudget] = useState('');
  const [editingBudgetCatId, setEditingBudgetCatId] = useState<string | null>(null);
  const [editingBudgetVal, setEditingBudgetVal] = useState('');

  // LLM
  const [llm, setLLM] = useState(settings.llm);
  const [llmProviders, setLlmProviders] = useState<LLMProviderMeta[]>([]);

  // Recurring Rules
  const [recurringRules, setRecurringRules] = useState<RecurringRule[]>([]);
  const [editingRecId, setEditingRecId] = useState<string | null>(null);
  const emptyRecForm = () => ({
    name: '',
    tx_type: 'expense' as TxType,
    amount: '',
    merchant: '',
    category_id: categories[0]?.id || '',
    payment_method: settings.general.payment_methods?.[0] || '',
    tags: '',
    note: '',
    frequency: 'monthly' as 'daily' | 'weekly' | 'monthly',
    day_of_week: 1,
    day_of_month: 1,
    next_run_date: new Date().toISOString().slice(0, 10),
  });
  const [newRec, setNewRec] = useState(emptyRecForm);
  const [llmTesting, setLlmTesting] = useState(false);
  const [llmTestSample, setLlmTestSample] = useState('You spent 85.00 at Starbucks using Credit Card.');
  const [llmTestResult, setLlmTestResult] = useState<{
    ok: boolean;
    latency_ms: number;
    error?: string;
    extracted?: unknown;
  } | null>(null);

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
  const [editingCSVId, setEditingCSVId] = useState<string | null>(null);
  const emptyCSVForm = (): Partial<CSVProfile> => ({
    name: '',
    encoding: 'auto',
    delimiter: ',',
    skip_rows: 0,
    date_column: '',
    merchant_column: '',
    amount_column: '',
    type_column: '',
    expense_type_values: '',
    currency: settings.general.default_currency || 'USD',
    payment_method: '',
    sign_mode: 'positive_expense',
  });
  const [newCSV, setNewCSV] = useState<Partial<CSVProfile>>(emptyCSVForm);

  // Rules
  const [rules, setRules] = useState<Rule[]>([]);
  const [editingRuleId, setEditingRuleId] = useState<string | null>(null);
  const [ruleTestInput, setRuleTestInput] = useState({
    scope: 'push',
    app_name: 'BankApp',
    merchant: '',
    text: '',
  });
  const [ruleTesting, setRuleTesting] = useState(false);
  const [ruleTestResult, setRuleTestResult] = useState<{
    prefilter_skipped: boolean;
    skip_reason?: string;
    matched_categorize?: boolean;
    category_id?: string;
    category_name?: string;
    payment_method?: string;
  } | null>(null);
  const emptyRuleForm = () => ({
    name: '',
    scope: 'push' as 'push' | 'email' | 'all',
    rule_type: 'keyword_blacklist' as
      | 'keyword_blacklist'
      | 'app_whitelist'
      | 'app_blacklist'
      | 'categorize',
    pattern: '',
    match_type: 'contains' as 'contains' | 'exact' | 'regex',
    category_id: '',
    payment_method: '',
    reason: '',
    priority: 50,
  });
  const [newRule, setNewRule] = useState(emptyRuleForm);

  // Channels / Notification Targets
  const [targetTypes, setTargetTypes] = useState<NotificationTargetMeta[]>([]);
  const [channels, setChannels] = useState<NotificationChannel[]>([]);
  const [editingChannelId, setEditingChannelId] = useState<string | null>(null);
  const emptyChannelForm = (defaultType = 'telegram') => ({
    name: '',
    type: defaultType,
    fields: {} as Record<string, string>,
    ignore_rule_skips: false,
    interactive_bot: defaultType === 'telegram',
    events: ['expense.recorded', 'event.skipped', 'event.needs_review'],
  });
  const [newChannel, setNewChannel] = useState(() => emptyChannelForm('telegram'));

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
    setCurrency(settings.general.default_currency || 'USD');
    setTimezone(settings.general.timezone || 'UTC');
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
    const [r, ch, profs, regPresets, chTypes, providers, recs] = await Promise.all([
      api.listRules(),
      api.listChannels(),
      api.listCSVProfiles(),
      api.listRegionPresets(),
      api.listChannelTypes(),
      api.listLLMProviders(),
      api.listRecurring(),
    ]);
    setRules(r);
    setChannels(ch);
    setCsvProfiles(profs);
    setPresets(regPresets);
    setTargetTypes(chTypes);
    setLlmProviders(providers);
    setRecurringRules(recs);
  };

  useEffect(() => {
    loadRulesAndChannels();
  }, []);

  const flash = (text: string) => {
    setMsg(text);
    setTimeout(() => setMsg(''), 3500);
  };

  const applyPreset = async (preset: RegionPreset) => {
    setApplyingPreset(preset.id);
    try {
      await api.applyRegionPreset(preset.id, true);
      await loadRulesAndChannels();
      onRefreshAll();
      flash(`✅ 已套用「${preset.name}」預設包（貨幣・時區・付款方式・CSV 格式）`);
    } catch (err) {
      flash(`❌ 套用失敗：${(err as Error).message}`);
    } finally {
      setApplyingPreset(null);
    }
  };

  const saveGeneral = async (e: React.FormEvent) => {
    e.preventDefault();
    const payment_methods = pmInput
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
    await api.updateGeneralSettings({
      default_currency: currency.trim().toUpperCase() || 'USD',
      timezone: timezone.trim() || 'UTC',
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

  const startEditCategoryBudget = (c: Category) => {
    setEditingBudgetCatId(c.id);
    setEditingBudgetVal(String(c.budget_monthly || 0));
  };

  const saveCategoryBudget = async (c: Category) => {
    const budget = Number(editingBudgetVal);
    if (Number.isNaN(budget) || budget < 0) return;
    await api.updateCategory(c.id, { ...c, budget_monthly: budget });
    setEditingBudgetCatId(null);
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

  const testLLMConnection = async () => {
    setLlmTesting(true);
    setLlmTestResult(null);
    try {
      const res = await api.testLLM(llm, llmTestSample);
      setLlmTestResult(res);
    } catch (err) {
      setLlmTestResult({ ok: false, latency_ms: 0, error: (err as Error).message });
    } finally {
      setLlmTesting(false);
    }
  };

  const savePrompts = async (e: React.FormEvent) => {
    e.preventDefault();
    await api.updateLLMSettings(llm);
    onRefreshAll();
    flash('✅ 已儲存 AI Prompt 設定');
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
      flash('↩️ 已載入預設系統 Prompt（記得按「儲存 Prompt 設定」）');
    } catch (err) {
      flash(`❌ 讀取預設 Prompt 失敗: ${(err as Error).message}`);
    }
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
    if (editingCSVId) {
      await api.updateCSVProfile(editingCSVId, newCSV);
      setEditingCSVId(null);
      flash('✅ 已更新 CSV Profile');
    } else {
      await api.createCSVProfile(newCSV);
      flash('✅ 已新增 CSV Profile');
    }
    setNewCSV(emptyCSVForm());
    await loadRulesAndChannels();
  };

  const startEditCSVProfile = (p: CSVProfile) => {
    setEditingCSVId(p.id);
    setNewCSV({
      name: p.name,
      encoding: p.encoding || 'auto',
      delimiter: p.delimiter || ',',
      skip_rows: p.skip_rows || 0,
      date_column: p.date_column || '',
      merchant_column: p.merchant_column || '',
      amount_column: p.amount_column || '',
      type_column: p.type_column || '',
      expense_type_values: p.expense_type_values || '',
      currency: p.currency || settings.general.default_currency || 'USD',
      payment_method: p.payment_method || '',
      sign_mode: p.sign_mode || 'positive_expense',
    });
  };

  const cancelEditCSVProfile = () => {
    setEditingCSVId(null);
    setNewCSV(emptyCSVForm());
  };

  const deleteCSVProfile = async (id: string) => {
    if (!confirm('確定刪除此 CSV Profile？')) return;
    await api.deleteCSVProfile(id);
    await loadRulesAndChannels();
  };

  const addRule = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newRule.name.trim() || !newRule.pattern.trim()) return;
    const payload = {
      name: newRule.name.trim(),
      scope: newRule.scope,
      rule_type: newRule.rule_type,
      pattern: newRule.pattern.trim(),
      match_type: newRule.match_type,
      priority: Number(newRule.priority) || 50,
      action: {
        category_id: newRule.category_id || undefined,
        payment_method: newRule.payment_method || undefined,
        reason: newRule.reason || undefined,
      },
    };
    if (editingRuleId) {
      const current = rules.find((r) => r.id === editingRuleId);
      await api.updateRule(editingRuleId, {
        ...payload,
        enabled: current?.enabled ?? true,
      });
      setEditingRuleId(null);
      flash('✅ 已更新規則');
    } else {
      await api.createRule({
        ...payload,
        enabled: true,
      });
      flash('✅ 已新增規則');
    }
    setNewRule(emptyRuleForm());
    await loadRulesAndChannels();
  };

  const startEditRule = (r: Rule) => {
    setEditingRuleId(r.id);
    setNewRule({
      name: r.name,
      scope: r.scope,
      rule_type: r.rule_type,
      pattern: r.pattern,
      match_type: r.match_type,
      category_id: r.action?.category_id || '',
      payment_method: r.action?.payment_method || '',
      reason: r.action?.reason || '',
      priority: r.priority || 50,
    });
  };

  const cancelEditRule = () => {
    setEditingRuleId(null);
    setNewRule(emptyRuleForm());
  };

  const runRuleTest = async () => {
    setRuleTesting(true);
    try {
      const res = await api.testRules(ruleTestInput);
      setRuleTestResult(res);
    } catch (err) {
      flash(`❌ 測試失敗: ${(err as Error).message}`);
    } finally {
      setRuleTesting(false);
    }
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

  const resetReportTemplate = async () => {
    try {
      const res = await api.getDefaultReportTemplate();
      setReportCfg({ ...reportCfg, template: res.template });
      flash('↩️ 已載入預設報告模板（記得按「儲存所有報告排程設定」）');
    } catch (err) {
      flash(`❌ 讀取預設模板失敗：${(err as Error).message}`);
    }
  };

  const saveRecurring = async (e: React.FormEvent) => {
    e.preventDefault();
    const amt = Number(newRec.amount);
    if (!newRec.name.trim() || !amt || amt <= 0) return;
    const payload = {
      name: newRec.name.trim(),
      tx_type: newRec.tx_type,
      amount: amt,
      currency: settings.general.default_currency || 'USD',
      merchant: newRec.merchant.trim() || newRec.name.trim(),
      category_id: newRec.category_id,
      payment_method: newRec.payment_method.trim(),
      tags: newRec.tags
        .split(',')
        .map((s) => s.trim().replace(/^#/, ''))
        .filter(Boolean),
      note: newRec.note.trim(),
      frequency: newRec.frequency,
      day_of_week: Number(newRec.day_of_week) || 1,
      day_of_month: Number(newRec.day_of_month) || 1,
      next_run_date: newRec.next_run_date || new Date().toISOString().slice(0, 10),
    };
    if (editingRecId) {
      const cur = recurringRules.find((x) => x.id === editingRecId);
      await api.updateRecurring(editingRecId, { ...payload, enabled: cur?.enabled ?? true });
      setEditingRecId(null);
      flash('✅ 已更新固定帳單');
    } else {
      await api.createRecurring({ ...payload, enabled: true });
      flash('✅ 已新增固定帳單');
    }
    setNewRec(emptyRecForm());
    await loadRulesAndChannels();
  };

  const startEditRecurring = (r: RecurringRule) => {
    setEditingRecId(r.id);
    setNewRec({
      name: r.name,
      tx_type: r.tx_type || 'expense',
      amount: String(r.amount),
      merchant: r.merchant || '',
      category_id: r.category_id || '',
      payment_method: r.payment_method || '',
      tags: (r.tags || []).join(', '),
      note: r.note || '',
      frequency: r.frequency || 'monthly',
      day_of_week: r.day_of_week || 1,
      day_of_month: r.day_of_month || 1,
      next_run_date: r.next_run_date || new Date().toISOString().slice(0, 10),
    });
  };

  const toggleRecurring = async (r: RecurringRule) => {
    await api.updateRecurring(r.id, { ...r, enabled: !r.enabled });
    await loadRulesAndChannels();
  };

  const deleteRecurring = async (id: string) => {
    await api.deleteRecurring(id);
    await loadRulesAndChannels();
  };

  const runRecurringNow = async () => {
    const res = await api.runRecurringNow();
    await loadRulesAndChannels();
    onRefreshAll();
    flash(`🔁 已執行到期固定帳單：新增 ${res.created_count} 筆交易`);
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

  const buildChannelConfig = (form: typeof newChannel): ChannelConfig => {
    const f = form.fields;
    const knownKeys = new Set([
      'bot_token',
      'chat_id',
      'url',
      'secret',
      'payload_template',
      'smtp_host',
      'smtp_port',
      'smtp_username',
      'smtp_password',
      'from_email',
      'to_email',
    ]);
    const params: Record<string, string> = {};
    Object.entries(f).forEach(([k, v]) => {
      if (!knownKeys.has(k) && v.trim()) {
        params[k] = v.trim();
      }
    });
    const smtpPortNum = f.smtp_port ? Number(f.smtp_port) : undefined;
    return {
      bot_token: f.bot_token?.trim() || undefined,
      chat_id: f.chat_id?.trim() || undefined,
      url: f.url?.trim() || undefined,
      secret: f.secret?.trim() || undefined,
      payload_template: f.payload_template?.trim() || undefined,
      smtp_host: f.smtp_host?.trim() || undefined,
      smtp_port: smtpPortNum && !Number.isNaN(smtpPortNum) ? smtpPortNum : undefined,
      smtp_username: f.smtp_username?.trim() || undefined,
      smtp_password: f.smtp_password?.trim() || undefined,
      from_email: f.from_email?.trim() || undefined,
      to_email: f.to_email?.trim() || undefined,
      params: Object.keys(params).length > 0 ? params : undefined,
      ignore_rule_skips: form.ignore_rule_skips,
      interactive_bot: form.type === 'telegram' ? form.interactive_bot : false,
    };
  };

  const configToFields = (cfg?: ChannelConfig): Record<string, string> => {
    if (!cfg) return {};
    const out: Record<string, string> = { ...(cfg.params || {}) };
    if (cfg.bot_token) out.bot_token = cfg.bot_token;
    if (cfg.chat_id) out.chat_id = cfg.chat_id;
    if (cfg.url) out.url = cfg.url;
    if (cfg.secret) out.secret = cfg.secret;
    if (cfg.payload_template) out.payload_template = cfg.payload_template;
    if (cfg.smtp_host) out.smtp_host = cfg.smtp_host;
    if (cfg.smtp_port) out.smtp_port = String(cfg.smtp_port);
    if (cfg.smtp_username) out.smtp_username = cfg.smtp_username;
    if (cfg.smtp_password) out.smtp_password = cfg.smtp_password;
    if (cfg.from_email) out.from_email = cfg.from_email;
    if (cfg.to_email) out.to_email = cfg.to_email;
    return out;
  };

  const addChannel = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newChannel.name.trim()) return;
    const payload = {
      name: newChannel.name.trim(),
      type: newChannel.type,
      events: newChannel.events,
      config: buildChannelConfig(newChannel),
    };
    try {
      if (editingChannelId) {
        const current = channels.find((c) => c.id === editingChannelId);
        await api.updateChannel(editingChannelId, {
          ...payload,
          enabled: current?.enabled ?? true,
        });
        setEditingChannelId(null);
        flash('✅ 已更新通知目標');
      } else {
        await api.createChannel({
          ...payload,
          enabled: true,
        });
        flash('✅ 已新增通知目標');
      }
      setNewChannel(emptyChannelForm(targetTypes[0]?.type || 'telegram'));
      await loadRulesAndChannels();
    } catch (err) {
      flash(`❌ 儲存失敗：${err instanceof Error ? err.message : 'unknown'}`);
    }
  };

  const startEditChannel = (ch: NotificationChannel) => {
    setEditingChannelId(ch.id);
    setNewChannel({
      name: ch.name,
      type: ch.type,
      fields: configToFields(ch.config),
      ignore_rule_skips: !!ch.config?.ignore_rule_skips,
      interactive_bot: ch.config?.interactive_bot ?? ch.type === 'telegram',
      events: ch.events?.length ? ch.events : ['expense.recorded'],
    });
  };

  const cancelEditChannel = () => {
    setEditingChannelId(null);
    setNewChannel(emptyChannelForm(targetTypes[0]?.type || 'telegram'));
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

  const navGroups: Array<{
    groupLabel: string;
    items: Array<{ id: SettingsTab; label: string; icon: React.ComponentType<{ className?: string }> }>;
  }> = [
    {
      groupLabel: t('settings.group.basic'),
      items: [
        { id: 'general', label: t('settings.tab.general'), icon: Sliders },
        { id: 'categories', label: t('settings.tab.categories'), icon: Tags },
        { id: 'recurring', label: t('settings.tab.recurring'), icon: Repeat },
      ],
    },
    {
      groupLabel: t('settings.group.ingest'),
      items: [
        { id: 'push', label: t('settings.tab.push'), icon: Smartphone },
        { id: 'email', label: t('settings.tab.email'), icon: Mail },
        { id: 'csv', label: t('settings.tab.csv'), icon: FileSpreadsheet },
      ],
    },
    {
      groupLabel: t('settings.group.automation'),
      items: [
        { id: 'rules', label: t('settings.tab.rules'), icon: Filter },
        { id: 'dedup', label: t('settings.tab.dedup'), icon: GitMerge },
        { id: 'llm', label: t('settings.tab.llm'), icon: Bot },
        { id: 'prompts', label: t('settings.tab.prompts'), icon: Sparkles },
      ],
    },
    {
      groupLabel: t('settings.group.system'),
      items: [
        { id: 'notify', label: t('settings.tab.notify'), icon: Bell },
        { id: 'reports', label: t('settings.tab.reports'), icon: CalendarClock },
        { id: 'backup', label: t('settings.tab.backup'), icon: HardDrive },
      ],
    },
  ];

  const activeNavItem = navGroups.flatMap((g) => g.items).find((i) => i.id === tab);

  return (
    <div className="space-y-5">
      {/* Page Header */}
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2.5">
          <h1 className="text-xl font-bold text-white">{t('settings.title')}</h1>
          {appVersion && (
            <span className="text-[11px] font-mono px-2 py-0.5 rounded-full bg-slate-800/90 text-slate-300 border border-slate-700/80">
              {appVersion}
            </span>
          )}
        </div>
      </div>

      {/* Floating Toast */}
      {msg && (
        <div className="fixed bottom-20 md:bottom-6 right-4 z-50 max-w-sm px-4 py-2.5 rounded-xl bg-slate-900/95 backdrop-blur-md text-emerald-300 border border-emerald-500/40 shadow-xl shadow-black/40 text-xs font-medium">
          {msg}
        </div>
      )}

      {/* Mobile Section Selector */}
      <div className="lg:hidden">
        <select
          aria-label={t('settings.title')}
          value={tab}
          onChange={(e) => setTab(e.target.value as SettingsTab)}
          className="w-full px-3.5 py-2.5 rounded-xl bg-slate-900 border border-slate-700 text-sm font-medium text-white focus:outline-none focus:border-emerald-500"
        >
          {navGroups.map((g) => (
            <optgroup key={g.groupLabel} label={g.groupLabel}>
              {g.items.map((item) => (
                <option key={item.id} value={item.id}>
                  {item.label}
                </option>
              ))}
            </optgroup>
          ))}
        </select>
      </div>

      {/* 2-Column Grouped Settings Layout */}
      <div className="grid grid-cols-1 lg:grid-cols-[220px_1fr] gap-6 items-start">
        {/* Desktop Vertical Grouped Sidebar */}
        <aside className="hidden lg:block sticky top-6 space-y-5 p-3 rounded-2xl bg-slate-900/70 border border-slate-800/90">
          {navGroups.map((group) => (
            <div key={group.groupLabel} className="space-y-1">
              <div className="px-2.5 pb-1 text-[11px] font-semibold uppercase tracking-wider text-slate-500">
                {group.groupLabel}
              </div>
              {group.items.map((item) => {
                const Icon = item.icon;
                const active = tab === item.id;
                return (
                  <button
                    key={item.id}
                    type="button"
                    onClick={() => setTab(item.id)}
                    className={`w-full flex items-center gap-2.5 px-2.5 py-2 rounded-xl text-xs font-medium text-left transition ${
                      active
                        ? 'bg-emerald-500/15 text-emerald-300 border border-emerald-500/30'
                        : 'text-slate-400 hover:text-white hover:bg-slate-800/60 border border-transparent'
                    }`}
                  >
                    <Icon className="w-3.5 h-3.5 shrink-0" />
                    <span className="truncate">{item.label}</span>
                  </button>
                );
              })}
            </div>
          ))}
        </aside>

        {/* Active Settings Content Panel */}
        <div className="min-w-0 space-y-4">
          {activeNavItem && (
            <div className="hidden lg:flex items-center gap-2 pb-1 border-b border-slate-800/80">
              <activeNavItem.icon className="w-4 h-4 text-emerald-400" />
              <h2 className="text-base font-semibold text-white">{activeNavItem.label}</h2>
            </div>
          )}

      {/* 1. General & Currency */}
      {tab === 'general' && (
        <div className="space-y-4">
          {presets.length > 0 && (
            <details className="group p-4 rounded-2xl bg-slate-900 border border-slate-800">
              <summary className="cursor-pointer list-none flex items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <Globe className="w-4 h-4 text-emerald-400" />
                  <h2 className="text-sm font-semibold text-white">地區預設包 (Region Presets)</h2>
                </div>
                <div className="flex items-center gap-1.5 text-[11px] text-slate-400">
                  <span>一鍵切換貨幣 / 時區 / 付款方式</span>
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
                        {applyingPreset === p.id ? '套用中...' : '一鍵套用'}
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
            <h2 className="text-sm font-semibold text-white">基本參數</h2>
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
              className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400 transition"
            >
              儲存基本設定
            </button>
          </form>
        </div>
      )}

      {/* 1b. Categories & Budgets */}
      {tab === 'categories' && (
        <div className="space-y-4">
          <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
            <h2 className="text-sm font-semibold text-white">支出分類與每月預算</h2>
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
                  className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-800 space-y-2"
                >
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2 min-w-0">
                      <span>{c.icon}</span>
                      <span className="w-2.5 h-2.5 rounded-full shrink-0" style={{ backgroundColor: c.color }} />
                      <span className="text-sm text-slate-200 truncate">{c.name}</span>
                      {c.budget_monthly > 0 && editingBudgetCatId !== c.id && (
                        <span className="text-[11px] text-slate-400">
                          (預算 {c.budget_monthly.toLocaleString()})
                        </span>
                      )}
                    </div>
                    <div className="flex items-center gap-1 shrink-0">
                      <button
                        type="button"
                        onClick={() => startEditCategoryBudget(c)}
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
                  {editingBudgetCatId === c.id && (
                    <div className="flex items-center gap-1.5 pt-1 border-t border-slate-800/80">
                      <input
                        type="number"
                        min={0}
                        step="any"
                        value={editingBudgetVal}
                        onChange={(e) => setEditingBudgetVal(e.target.value)}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter') {
                            e.preventDefault();
                            saveCategoryBudget(c);
                          }
                        }}
                        placeholder="0 = 不設上限"
                        className="flex-1 min-w-0 px-2 py-1 rounded-lg bg-slate-900 border border-slate-700 text-xs text-white"
                      />
                      <button
                        type="button"
                        onClick={() => saveCategoryBudget(c)}
                        className="px-2.5 py-1 rounded-lg bg-emerald-500 text-slate-950 font-semibold text-[11px] hover:bg-emerald-400"
                      >
                        儲存
                      </button>
                      <button
                        type="button"
                        onClick={() => setEditingBudgetCatId(null)}
                        className="px-2 py-1 rounded-lg bg-slate-800 text-slate-300 text-[11px] hover:bg-slate-700"
                      >
                        取消
                      </button>
                    </div>
                  )}
                </div>
              ))}
            </div>
          </div>
        </div>
      )}

      {/* Backup & Restore */}
      {tab === 'backup' && (
        <div className="p-5 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
          <div>
            <h2 className="text-sm font-semibold text-white">設定及規則備份 (Export / Import JSON)</h2>
            <p className="text-xs text-slate-400 mt-1">
              匯出或還原所有分類、規則、通知目標、CSV 格式與系統設定（唔包含交易明細，交易明細請到「交易紀錄」匯出 CSV）。
            </p>
          </div>
          <div className="flex flex-wrap gap-2.5 pt-1">
            <button
              type="button"
              onClick={handleExport}
              className="flex items-center gap-1.5 px-4 py-2 rounded-xl bg-slate-800 hover:bg-slate-700 text-xs font-medium text-white transition"
            >
              <Download className="w-4 h-4" /> 匯出所有設定 JSON
            </button>
            <label className="flex items-center gap-1.5 px-4 py-2 rounded-xl bg-emerald-500/20 hover:bg-emerald-500/30 border border-emerald-500/30 text-xs font-medium text-emerald-300 cursor-pointer transition">
              <Upload className="w-4 h-4" /> 匯入設定 JSON
              <input type="file" accept="application/json" onChange={handleImport} className="hidden" />
            </label>
          </div>
        </div>
      )}

      {/* 2. Recurring Rules */}
      {tab === 'recurring' && (
        <div className="space-y-4">
          <form
            onSubmit={saveRecurring}
            className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3"
          >
            <div className="flex items-center justify-between gap-2">
              <h2 className="text-sm font-semibold text-white">
                {editingRecId ? '編輯固定週期帳單 / 收入' : '新增固定週期帳單 / 定期收入'}
              </h2>
              <div className="flex items-center gap-2">
                {editingRecId && (
                  <button
                    type="button"
                    onClick={() => {
                      setEditingRecId(null);
                      setNewRec(emptyRecForm());
                    }}
                    className="text-xs text-slate-400 hover:text-white"
                  >
                    取消編輯
                  </button>
                )}
                <button
                  type="button"
                  onClick={runRecurringNow}
                  className="flex items-center gap-1 px-3 py-1.5 rounded-xl bg-sky-500/20 border border-sky-500/30 text-sky-300 text-xs font-semibold hover:bg-sky-500/30"
                >
                  <Play className="w-3.5 h-3.5" /> 立即執行到期項目
                </button>
              </div>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
              <input
                type="text"
                placeholder="名稱 (e.g. 租屋 / Netflix / 每月出糧)"
                value={newRec.name}
                onChange={(e) => setNewRec({ ...newRec, name: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <select
                value={newRec.tx_type}
                onChange={(e) => setNewRec({ ...newRec, tx_type: e.target.value as TxType })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              >
                <option value="expense">💸 固定支出</option>
                <option value="income">💵 固定收入</option>
                <option value="transfer">🔄 固定轉帳</option>
              </select>
              <input
                type="number"
                step="any"
                placeholder={`金額 (${settings.general.default_currency || 'USD'})`}
                value={newRec.amount}
                onChange={(e) => setNewRec({ ...newRec, amount: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-4 gap-2.5">
              <select
                value={newRec.category_id}
                onChange={(e) => setNewRec({ ...newRec, category_id: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              >
                <option value="">選擇分類</option>
                {categories.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.icon} {c.name}
                  </option>
                ))}
              </select>
              <input
                type="text"
                placeholder="付款方式 (e.g. Credit Card)"
                value={newRec.payment_method}
                onChange={(e) => setNewRec({ ...newRec, payment_method: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <select
                value={newRec.frequency}
                onChange={(e) =>
                  setNewRec({ ...newRec, frequency: e.target.value as 'daily' | 'weekly' | 'monthly' })
                }
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              >
                <option value="monthly">每月 (Monthly)</option>
                <option value="weekly">每週 (Weekly)</option>
                <option value="daily">每日 (Daily)</option>
              </select>
              <input
                type="date"
                title="下次執行日期"
                value={newRec.next_run_date}
                onChange={(e) => setNewRec({ ...newRec, next_run_date: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              <input
                type="text"
                placeholder="標籤 Tags（逗號分隔，例如 subscription, fixed）"
                value={newRec.tags}
                onChange={(e) => setNewRec({ ...newRec, tags: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <input
                type="text"
                placeholder="備註 (選填)"
                value={newRec.note}
                onChange={(e) => setNewRec({ ...newRec, note: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>

            <button
              type="submit"
              className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400"
            >
              {editingRecId ? '儲存固定帳單修改' : '新增固定帳單'}
            </button>
          </form>

          <div className="rounded-2xl bg-slate-900 border border-slate-800 divide-y divide-slate-800">
            {recurringRules.length === 0 ? (
              <div className="p-6 text-center text-xs text-slate-500">尚未設定任何固定週期帳單</div>
            ) : (
              recurringRules.map((r) => (
                <div key={r.id} className="p-3.5 flex items-center justify-between gap-3">
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-sm font-semibold text-white">{r.name}</span>
                      <span className="px-2 py-0.5 rounded bg-slate-800 text-[11px] text-emerald-300">
                        {r.amount} {r.currency} · {r.tx_type}
                      </span>
                      <span className="px-2 py-0.5 rounded bg-slate-800 text-[11px] text-slate-300">
                        {r.frequency} · 下次 {r.next_run_date}
                      </span>
                    </div>
                    {(r.tags || []).length > 0 && (
                      <div className="flex flex-wrap gap-1 mt-1">
                        {(r.tags || []).map((tg) => (
                          <span key={tg} className="text-[10px] px-1.5 py-0.5 rounded bg-purple-500/15 text-purple-300">
                            #{tg}
                          </span>
                        ))}
                      </div>
                    )}
                  </div>
                  <div className="flex items-center gap-2 shrink-0">
                    <button
                      onClick={() => startEditRecurring(r)}
                      title="編輯"
                      className="p-1.5 text-slate-400 hover:text-emerald-300"
                    >
                      <Pencil className="w-4 h-4" />
                    </button>
                    <button
                      onClick={() => toggleRecurring(r)}
                      className={`px-2.5 py-1 rounded-lg text-xs font-medium ${
                        r.enabled ? 'bg-emerald-500/20 text-emerald-300' : 'bg-slate-800 text-slate-500'
                      }`}
                    >
                      {r.enabled ? '啟用中' : '已停用'}
                    </button>
                    <button
                      onClick={() => deleteRecurring(r.id)}
                      className="p-1.5 text-slate-500 hover:text-red-400"
                    >
                      <Trash2 className="w-4 h-4" />
                    </button>
                  </div>
                </div>
              ))
            )}
          </div>
        </div>
      )}

      {/* 2b. Filter & Categorize Rules */}
      {tab === 'rules' && (
        <div className="space-y-4">
          <form
            onSubmit={addRule}
            className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3"
          >
            <div className="flex items-center justify-between gap-2">
              <h2 className="text-sm font-semibold text-white">
                {editingRuleId ? '編輯過濾 / 自動分類規則' : '新增過濾 / 自動分類規則'}
              </h2>
              {editingRuleId && (
                <button
                  type="button"
                  onClick={cancelEditRule}
                  className="text-xs text-slate-400 hover:text-white"
                >
                  取消編輯
                </button>
              )}
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
              <input
                type="text"
                placeholder="規則名稱 (e.g. 廣告通知過濾)"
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
                placeholder="匹配 Pattern (e.g. coupon|promo|優惠 或 Starbucks)"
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

            <div className="flex items-center gap-2">
              <button
                type="submit"
                className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400"
              >
                {editingRuleId ? '儲存規則修改' : '新增規則'}
              </button>
              {editingRuleId && (
                <button
                  type="button"
                  onClick={cancelEditRule}
                  className="px-3 py-2 rounded-xl bg-slate-800 text-slate-300 text-xs hover:bg-slate-700"
                >
                  取消
                </button>
              )}
            </div>
          </form>

          {/* Rule Tester (Dry-Run) */}
          <details className="group p-4 rounded-2xl bg-slate-900 border border-slate-800">
            <summary className="cursor-pointer list-none flex items-center justify-between">
              <h3 className="text-sm font-semibold text-white">規則測試器 (Dry-Run)</h3>
              <div className="flex items-center gap-1.5 text-[11px] text-slate-400">
                <span>模擬通知 / Email，唔會寫入記帳</span>
                <ChevronDown className="w-4 h-4 transition-transform group-open:rotate-180" />
              </div>
            </summary>
            <div className="space-y-3 mt-3">
            <div className="grid grid-cols-1 sm:grid-cols-4 gap-2.5">
              <select
                value={ruleTestInput.scope}
                onChange={(e) => setRuleTestInput({ ...ruleTestInput, scope: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              >
                <option value="push">Push 來源</option>
                <option value="email">Email 來源</option>
                <option value="all">全部來源</option>
              </select>
              <input
                type="text"
                placeholder="App 名稱 / 寄件者 (e.g. BankApp 或 alerts@bank.com)"
                value={ruleTestInput.app_name}
                onChange={(e) => setRuleTestInput({ ...ruleTestInput, app_name: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <input
                type="text"
                placeholder="商戶名稱 (選填)"
                value={ruleTestInput.merchant}
                onChange={(e) => setRuleTestInput({ ...ruleTestInput, merchant: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <button
                type="button"
                onClick={runRuleTest}
                disabled={ruleTesting}
                className="flex items-center justify-center gap-1.5 px-3 py-2 rounded-xl bg-sky-500/20 border border-sky-500/30 text-sky-300 text-xs font-semibold hover:bg-sky-500/30 disabled:opacity-50"
              >
                <Play className="w-3.5 h-3.5" />
                {ruleTesting ? '測試中...' : '測試匹配'}
              </button>
            </div>
            <input
              type="text"
              placeholder="輸入測試原文 / 通知內容 (e.g. Paid 85.00 at Starbucks)"
              value={ruleTestInput.text}
              onChange={(e) => setRuleTestInput({ ...ruleTestInput, text: e.target.value })}
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
            />
            {ruleTestResult && (
              <div
                className={`p-3 rounded-xl border text-xs space-y-1 ${
                  !ruleTestResult.prefilter_skipped
                    ? 'bg-emerald-500/10 border-emerald-500/30 text-emerald-200'
                    : 'bg-amber-500/10 border-amber-500/30 text-amber-200'
                }`}
              >
                <div className="font-semibold">
                  結果：
                  {!ruleTestResult.prefilter_skipped
                    ? '✅ 放行處理 (Allowed)'
                    : '⛔ 被過濾略過 (Skipped)'}
                </div>
                {ruleTestResult.skip_reason && <div>命中 / 略過原因：{ruleTestResult.skip_reason}</div>}
                {ruleTestResult.matched_categorize && (
                  <div>
                    自動分類：
                    {ruleTestResult.category_name ||
                      categories.find((c) => c.id === ruleTestResult.category_id)?.name ||
                      ruleTestResult.category_id ||
                      '(未指定)'}
                  </div>
                )}
                {ruleTestResult.payment_method && (
                  <div>覆寫付款方式：{ruleTestResult.payment_method}</div>
                )}
              </div>
            )}
            </div>
          </details>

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
                    onClick={() => startEditRule(r)}
                    title="編輯規則"
                    className="p-1.5 text-slate-400 hover:text-emerald-300"
                  >
                    <Pencil className="w-4 h-4" />
                  </button>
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
                onChange={(e) => {
                  const nextId = e.target.value;
                  const meta = llmProviders.find((p) => p.id === nextId);
                  setLLM({
                    ...llm,
                    provider: nextId,
                    model: meta?.default_model || llm.model,
                  });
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
              <label className="block text-xs text-slate-400 mb-1">Model 模型</label>
              {(() => {
                const activeProvider = llmProviders.find((p) => p.id === llm.provider);
                const presetModels = activeProvider?.models || [];
                const isCustomModel = presetModels.length > 0 && !presetModels.includes(llm.model);
                const selectVal = isCustomModel ? '__custom__' : llm.model;
                return (
                  <div className="space-y-2">
                    {presetModels.length > 0 && (
                      <select
                        value={selectVal}
                        onChange={(e) => {
                          if (e.target.value === '__custom__') {
                            setLLM({ ...llm, model: '' });
                          } else {
                            setLLM({ ...llm, model: e.target.value });
                          }
                        }}
                        className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                      >
                        {presetModels.map((m) => (
                          <option key={m} value={m}>
                            {m}
                          </option>
                        ))}
                        <option value="__custom__">✏️ 自訂模型名稱 (Custom)...</option>
                      </select>
                    )}
                    {(presetModels.length === 0 || isCustomModel) && (
                      <input
                        type="text"
                        value={llm.model}
                        onChange={(e) => setLLM({ ...llm, model: e.target.value })}
                        placeholder="輸入自訂 Model 名稱 (e.g. llama3.2)"
                        className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                      />
                    )}
                  </div>
                );
              })()}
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

          <div className="flex flex-wrap items-center justify-between gap-2 p-3 rounded-xl bg-slate-950/60 border border-slate-800/90 text-xs">
            <span className="text-slate-400">
              想修改記帳擷取、消費報告、CSV 分類或 CSV 欄位偵測嘅系統 Prompt？
            </span>
            <button
              type="button"
              onClick={() => setTab('prompts')}
              className="inline-flex items-center gap-1.5 text-emerald-300 hover:text-emerald-200 font-medium"
            >
              <Sparkles className="w-3.5 h-3.5" />
              前往 AI Prompt 管理 →
            </button>
          </div>

          {/* LLM Connection Tester */}
          <details className="group p-3.5 rounded-xl bg-slate-950/70 border border-slate-800">
            <summary className="cursor-pointer list-none flex items-center justify-between text-xs font-semibold text-slate-300">
              <span>測試目前畫面設定（無需先儲存）</span>
              <ChevronDown className="w-4 h-4 text-slate-400 transition-transform group-open:rotate-180" />
            </summary>
            <div className="space-y-2.5 mt-2.5">
            <div className="flex flex-col sm:flex-row gap-2">
              <input
                type="text"
                value={llmTestSample}
                onChange={(e) => setLlmTestSample(e.target.value)}
                placeholder="輸入測試消費句子..."
                className="flex-1 px-3 py-2 rounded-xl bg-slate-900 border border-slate-700 text-xs text-white"
              />
              <button
                type="button"
                onClick={testLLMConnection}
                disabled={llmTesting}
                className="flex items-center justify-center gap-1.5 px-3.5 py-2 rounded-xl bg-sky-500/20 border border-sky-500/30 text-sky-300 text-xs font-semibold hover:bg-sky-500/30 disabled:opacity-50"
              >
                <Play className="w-3.5 h-3.5" />
                {llmTesting ? '測試 LLM 中...' : '測試 LLM 連線'}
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
                    ? `✅ LLM 回應成功（耗時 ${llmTestResult.latency_ms} ms）`
                    : `❌ LLM 連線或解析失敗（耗時 ${llmTestResult.latency_ms} ms）`}
                </div>
                {llmTestResult.error && <div className="break-all">{llmTestResult.error}</div>}
                {llmTestResult.extracted !== undefined && (
                  <pre className="mt-1 p-2 rounded bg-slate-950/80 text-[11px] overflow-x-auto text-slate-200">
                    {JSON.stringify(llmTestResult.extracted, null, 2)}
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
            儲存 LLM 設定
          </button>
        </form>
      )}

      {/* 3b. AI Prompt Management (dedicated page) */}
      {tab === 'prompts' && (
        <form onSubmit={savePrompts} className="space-y-4">
          <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <h2 className="text-sm font-semibold text-white">AI Prompt 管理</h2>
                <p className="text-xs text-slate-400 mt-0.5">
                  集中編輯系統內全部 4 個 AI 任務嘅 System Prompt 同額外指令，修改後即時套用。
                </p>
              </div>
              <button
                type="button"
                onClick={resetLLMPrompts}
                className="flex items-center gap-1.5 px-3 py-1.5 rounded-xl bg-slate-800 text-slate-200 text-xs hover:bg-slate-700"
              >
                <RotateCcw className="w-3.5 h-3.5" />
                重設全部為預設 Prompt
              </button>
            </div>

            <div>
              <label className="block text-xs font-medium text-slate-300 mb-1">
                額外自訂指令（Custom Instructions）
              </label>
              <p className="text-[11px] text-slate-400 mb-1.5">
                會透過 <code className="text-emerald-300">{'{{custom_instructions}}'}</code> 自動注入「記帳擷取 Prompt」，適合加入個人規則（例如排除特定通知或指定付款方式）。
              </p>
              <textarea
                rows={3}
                value={llm.custom_instructions}
                onChange={(e) => setLLM({ ...llm, custom_instructions: e.target.value })}
                className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>
          </div>

          {/* Prompt 1: Expense Extraction */}
          <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-2">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <label className="text-sm font-semibold text-white">
                1. 記帳擷取 System Prompt
              </label>
              <span className="text-[11px] px-2 py-0.5 rounded-full bg-slate-800 text-slate-300">
                Push / Email / 快捷輸入 / Telegram Bot 共用
              </span>
            </div>
            <p className="text-[11px] text-slate-400">
              支援佔位符：
              <code className="text-emerald-300">{'{{default_currency}}'}</code>、
              <code className="text-emerald-300">{'{{timezone}}'}</code>、
              <code className="text-emerald-300">{'{{categories}}'}</code>、
              <code className="text-emerald-300">{'{{payment_methods}}'}</code>、
              <code className="text-emerald-300">{'{{custom_instructions}}'}</code>
            </p>
            <textarea
              rows={9}
              value={llm.extraction_system_prompt || ''}
              onChange={(e) => setLLM({ ...llm, extraction_system_prompt: e.target.value })}
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs font-mono text-slate-100"
            />
          </div>

          {/* Prompt 2: Report Commentary */}
          <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-2">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <label className="text-sm font-semibold text-white">
                2. AI 消費報告點評 System Prompt
              </label>
              <span className="text-[11px] px-2 py-0.5 rounded-full bg-slate-800 text-slate-300">
                日報 / 週報 / 月報共用
              </span>
            </div>
            <p className="text-[11px] text-slate-400">
              控制定時報告嘅 AI 總結語氣、語言同字數限制。
            </p>
            <textarea
              rows={4}
              value={llm.report_system_prompt || ''}
              onChange={(e) => setLLM({ ...llm, report_system_prompt: e.target.value })}
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs font-mono text-slate-100"
            />
          </div>

          {/* Prompt 3: CSV Batch Categorization */}
          <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-2">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <label className="text-sm font-semibold text-white">
                3. CSV 批次自動分類 System Prompt
              </label>
              <span className="text-[11px] px-2 py-0.5 rounded-full bg-slate-800 text-slate-300">
                CSV 預覽時分類未知商戶
              </span>
            </div>
            <p className="text-[11px] text-slate-400">
              支援佔位符：<code className="text-emerald-300">{'{{categories}}'}</code>，要求模型回傳 JSON object 對應商戶名至分類名。
            </p>
            <textarea
              rows={4}
              value={llm.csv_categorize_system_prompt || ''}
              onChange={(e) =>
                setLLM({ ...llm, csv_categorize_system_prompt: e.target.value })
              }
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs font-mono text-slate-100"
            />
          </div>

          {/* Prompt 4: CSV Schema Auto-Detection */}
          <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-2">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <label className="text-sm font-semibold text-white">
                4. CSV 自動偵測欄位 System Prompt
              </label>
              <span className="text-[11px] px-2 py-0.5 rounded-full bg-slate-800 text-slate-300">
                CSV 匯入自動識別欄位用
              </span>
            </div>
            <p className="text-[11px] text-slate-400">
              當啟發式規則未能辨認銀行 CSV 標題時，交由 LLM 推斷 <code className="text-emerald-300">date_column</code>、<code className="text-emerald-300">merchant_column</code>、<code className="text-emerald-300">amount_column</code>、<code className="text-emerald-300">type_column</code> 同 <code className="text-emerald-300">sign_mode</code>。
            </p>
            <textarea
              rows={5}
              value={llm.csv_detect_system_prompt || ''}
              onChange={(e) =>
                setLLM({ ...llm, csv_detect_system_prompt: e.target.value })
              }
              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs font-mono text-slate-100"
            />
          </div>

          <div className="flex items-center gap-2">
            <button
              type="submit"
              className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400"
            >
              儲存 Prompt 設定
            </button>
          </div>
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
                placeholder="alerts@bank.com, card-notify, stripe, amazon"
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
                placeholder="receipt, payment, transaction, 消費通知"
                value={subjectKeywordsText}
                onChange={(e) => setSubjectKeywordsText(e.target.value)}
                className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>

            {emailCfg.last_sync_at && (
              <div className="text-xs text-slate-400">
                上次同步：{new Date(emailCfg.last_sync_at).toLocaleString()} (UID:{' '}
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

      {/* CSV Profiles (dedicated tab) */}
      {tab === 'csv' && (
        <div className="space-y-4">
          <div className="p-3 rounded-xl bg-sky-500/10 border border-sky-500/25 text-xs text-sky-200">
            💡 喺「CSV 匯入」頁直接上傳任何 CSV 檔案已經會自動識別欄位（日期 / 商戶 / 金額）；只有當你需要固定覆寫特定銀行嘅跳過行數、編碼或付款方式時，先需要喺呢度建立自訂範本。
          </div>
          <form
            onSubmit={addCSVProfile}
            className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3"
          >
            <div className="flex items-center justify-between gap-2">
              <h2 className="text-sm font-semibold text-white">
                {editingCSVId ? '編輯 CSV Profile' : '新增自訂 CSV 格式 (Profile)'}
              </h2>
              {editingCSVId && (
                <button
                  type="button"
                  onClick={cancelEditCSVProfile}
                  className="text-xs text-slate-400 hover:text-white"
                >
                  取消編輯
                </button>
              )}
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
              <input
                type="text"
                placeholder="格式名稱 (e.g. Visa / Bank CSV)"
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
                <option value="shift-jis">Shift-JIS</option>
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
                placeholder="日期欄名或索引 (e.g. Date 或 0)"
                value={newCSV.date_column || ''}
                onChange={(e) => setNewCSV({ ...newCSV, date_column: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <input
                type="text"
                placeholder="商戶欄名或索引 (e.g. Merchant 或 1)"
                value={newCSV.merchant_column || ''}
                onChange={(e) => setNewCSV({ ...newCSV, merchant_column: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <input
                type="text"
                placeholder="金額欄名或索引 (e.g. Amount 或 2)"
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
                placeholder="有效支出類型 (e.g. Debit / Payment)"
                value={newCSV.expense_type_values || ''}
                onChange={(e) => setNewCSV({ ...newCSV, expense_type_values: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <input
                type="text"
                placeholder="付款方式 (e.g. Credit Card)"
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
            <div className="flex items-center gap-2">
              <button
                type="submit"
                className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400"
              >
                {editingCSVId ? '儲存 Profile 修改' : '新增 CSV Profile'}
              </button>
              {editingCSVId && (
                <button
                  type="button"
                  onClick={cancelEditCSVProfile}
                  className="px-3 py-2 rounded-xl bg-slate-800 text-slate-300 text-xs hover:bg-slate-700"
                >
                  取消
                </button>
              )}
            </div>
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
                <div className="flex items-center gap-1 shrink-0">
                  <button
                    onClick={() => startEditCSVProfile(p)}
                    title="編輯 Profile"
                    className="p-1.5 text-slate-400 hover:text-emerald-300"
                  >
                    <Pencil className="w-4 h-4" />
                  </button>
                  <button
                    onClick={() => deleteCSVProfile(p.id)}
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

      {/* Dedup (dedicated tab) */}
      {tab === 'dedup' && (
        <form
          onSubmit={saveDedup}
          className="p-5 rounded-2xl bg-slate-900 border border-slate-800 space-y-4"
        >
          <h2 className="text-sm font-semibold text-white">跨來源去重偵測參數</h2>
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
            className="px-4 py-2 rounded-xl bg-emerald-500 hover:bg-emerald-400 text-slate-950 font-semibold text-xs transition"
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

                  {/* Per-report Notification Target Picker */}
                  <div>
                    <div className="text-xs text-slate-400 mb-1.5">
                      選擇發送到邊個通知目標（可為日報 / 週報 / 月報分別揀唔同目標，例如 Telegram / Email / Discord / Slack）：
                    </div>
                    {channels.length === 0 ? (
                      <div className="flex items-center gap-2 text-xs text-amber-300">
                        <span>尚未設定任何通知目標。</span>
                        <button
                          type="button"
                          onClick={() => setTab('notify')}
                          className="underline text-emerald-300 hover:text-emerald-200"
                        >
                          立即去新增通知目標 →
                        </button>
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

            {/* Editable Report Message Template */}
            <details className="group p-4 rounded-2xl bg-slate-900 border border-slate-800">
              <summary className="cursor-pointer list-none flex items-center justify-between gap-2">
                <h3 className="text-sm font-semibold text-white">進階：自訂報告排版模板 (Report Template)</h3>
                <ChevronDown className="w-4 h-4 text-slate-400 transition-transform group-open:rotate-180" />
              </summary>
              <div className="space-y-2.5 mt-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <p className="text-[11px] text-slate-400">
                  可用佔位符：
                  <code className="text-emerald-300">{'{{total_amount}}'}</code>、
                  <code className="text-emerald-300">{'{{currency}}'}</code>、
                  <code className="text-emerald-300">{'{{transaction_count}}'}</code>、
                  <code className="text-emerald-300">{'{{income_line}}'}</code>、
                  <code className="text-emerald-300">{'{{refund_line}}'}</code>、
                  <code className="text-emerald-300">{'{{delta_line}}'}</code>、
                  <code className="text-emerald-300">{'{{top_categories_block}}'}</code>、
                  <code className="text-emerald-300">{'{{top_merchants_block}}'}</code>、
                  <code className="text-emerald-300">{'{{ai_summary_block}}'}</code>
                </p>
                <button
                  type="button"
                  onClick={resetReportTemplate}
                  className="flex items-center gap-1.5 px-3 py-1.5 rounded-xl bg-slate-800 text-slate-200 text-xs hover:bg-slate-700"
                >
                  <RotateCcw className="w-3.5 h-3.5" /> 重設預設模板
                </button>
              </div>
              <textarea
                rows={7}
                placeholder="留空即使用系統預設報告排版..."
                value={reportCfg.template || ''}
                onChange={(e) => setReportCfg({ ...reportCfg, template: e.target.value })}
                className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs font-mono text-slate-100"
              />
              </div>
            </details>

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

      {/* 5. Notifications / Pluggable Targets */}
      {tab === 'notify' && (
        <div className="space-y-4">
          <form
            onSubmit={addChannel}
            className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3"
          >
            <div className="flex items-center justify-between gap-2">
              <h2 className="text-sm font-semibold text-white">
                {editingChannelId ? '編輯通知目標 (Notification Target)' : '新增通知目標 (Notification Target)'}
              </h2>
              {editingChannelId && (
                <button
                  type="button"
                  onClick={cancelEditChannel}
                  className="text-xs text-slate-400 hover:text-white"
                >
                  取消編輯
                </button>
              )}
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              <input
                type="text"
                placeholder="目標名稱 (e.g. 個人 Telegram / 每月報告 Email)"
                value={newChannel.name}
                onChange={(e) => setNewChannel({ ...newChannel, name: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <select
                value={newChannel.type}
                onChange={(e) => {
                  const nextType = e.target.value;
                  const meta = targetTypes.find((t) => t.type === nextType);
                  const defaults: Record<string, string> = {};
                  meta?.fields.forEach((f) => {
                    if (f.default) defaults[f.key] = f.default;
                  });
                  setNewChannel({
                    ...newChannel,
                    type: nextType,
                    fields: defaults,
                    interactive_bot: nextType === 'telegram',
                  });
                }}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              >
                {targetTypes.length > 0 ? (
                  targetTypes.map((t) => (
                    <option key={t.type} value={t.type}>
                      {t.name}
                    </option>
                  ))
                ) : (
                  <>
                    <option value="telegram">Telegram Bot</option>
                    <option value="email">Email (SMTP)</option>
                    <option value="discord">Discord Webhook</option>
                    <option value="slack">Slack Webhook</option>
                    <option value="ntfy">ntfy Push</option>
                    <option value="webhook">通用 Webhook (HTTP POST)</option>
                  </>
                )}
              </select>
            </div>

            {(() => {
              const activeMeta = targetTypes.find((t) => t.type === newChannel.type);
              if (!activeMeta) return null;
              return (
                <div className="space-y-2.5">
                  {activeMeta.description && (
                    <div className="text-xs text-slate-400">{activeMeta.description}</div>
                  )}
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                    {activeMeta.fields.map((field) => {
                      const val = newChannel.fields[field.key] ?? field.default ?? '';
                      if (field.type === 'textarea') {
                        return (
                          <div key={field.key} className="sm:col-span-2">
                            <label className="block text-xs text-slate-400 mb-1">
                              {field.label}
                              {field.required ? ' *' : ''}
                            </label>
                            <textarea
                              rows={3}
                              placeholder={field.placeholder}
                              value={val}
                              onChange={(e) =>
                                setNewChannel({
                                  ...newChannel,
                                  fields: { ...newChannel.fields, [field.key]: e.target.value },
                                })
                              }
                              className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs font-mono text-white"
                            />
                          </div>
                        );
                      }
                      return (
                        <div key={field.key}>
                          <label className="block text-xs text-slate-400 mb-1">
                            {field.label}
                            {field.required ? ' *' : ''}
                          </label>
                          <input
                            type={field.type}
                            placeholder={field.placeholder}
                            value={val}
                            onChange={(e) =>
                              setNewChannel({
                                ...newChannel,
                                fields: { ...newChannel.fields, [field.key]: e.target.value },
                              })
                            }
                            className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                          />
                        </div>
                      );
                    })}
                  </div>
                </div>
              );
            })()}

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

            <div className="flex items-center gap-2">
              <button
                type="submit"
                className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400"
              >
                {editingChannelId ? '儲存 Channel 修改' : '新增通知 Channel'}
              </button>
              {editingChannelId && (
                <button
                  type="button"
                  onClick={cancelEditChannel}
                  className="px-3 py-2 rounded-xl bg-slate-800 text-slate-300 text-xs hover:bg-slate-700"
                >
                  取消
                </button>
              )}
            </div>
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
                    onClick={() => startEditChannel(ch)}
                    title="編輯 Channel"
                    className="p-1.5 text-slate-400 hover:text-emerald-300"
                  >
                    <Pencil className="w-4 h-4" />
                  </button>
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

      {/* Push Webhook / Device Automation (dedicated tab) */}
      {tab === 'push' && (
        <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
          <h2 className="text-sm font-semibold text-white">Push Webhook / 裝置自動化設定</h2>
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
                  if (!confirm('重新產生 API Key 會令舊裝置自動化 / Webhook 失效，確定？')) return;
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
            <div className="font-semibold text-white">自動化轉發設定步驟（支援 iOS 捷徑 / Android Tasker / MacroDroid / 任何 Webhook）：</div>
            <ol className="list-decimal list-inside space-y-1 text-slate-400">
              <li>新增 HTTP 請求動作（例如 iOS 捷徑「取得 URL 的內容」或 Android Tasker HTTP Request）。</li>
              <li>URL 貼上上面個 Endpoint，方法揀 <code className="text-emerald-300">POST</code>。</li>
              <li>標頭 (Headers) 加 <code className="text-emerald-300">X-API-Key</code> = 上面嘅 API Key。</li>
              <li>要求內文揀 JSON（加 <code className="text-emerald-300">app</code>、<code className="text-emerald-300">title</code>、<code className="text-emerald-300">body</code>），或直接傳純文字 <code className="text-emerald-300">text</code> 都得。</li>
            </ol>
          </div>
        </div>
      )}
        </div>
      </div>
    </div>
  );
};
