import React, { useEffect, useRef, useState } from 'react';
import {
  ArrowDown,
  ArrowLeft,
  ArrowUp,
  Bell,
  Bot,
  CalendarClock,
  ChevronDown,
  ChevronRight,
  Copy,
  Download,
  Eye,
  EyeOff,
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
import { ReportCard } from '../components/ReportCard';
import { LOCALE_OPTIONS, type Locale, useI18n } from '../i18n';
import { copyText } from '../utils/clipboard';
import type {
  AllSettings,
  CSVProfile,
  Category,
  ChannelConfig,
  IMAPAccount,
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
  initialTab?: string;
  onTabChange?: (tab: string) => void;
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
  { id: 'expense.recorded', zh: '記帳成功 (Recorded)', en: 'Expense Recorded', ja: '記帳完了 (Recorded)' },
  { id: 'event.reconciled', zh: '自動對數成功 (Reconciled)', en: 'Auto Reconciled', ja: '自動照合 (Reconciled)' },
  { id: 'event.skipped', zh: '略過通知 (Skipped)', en: 'Event Skipped', ja: 'スキップ通知 (Skipped)' },
  { id: 'event.duplicate', zh: '重覆攔截 (Duplicate)', en: 'Duplicate Blocked', ja: '重複ブロック (Duplicate)' },
  { id: 'event.needs_review', zh: '待人工確認 (Needs Review)', en: 'Needs Review', ja: '要確認 (Needs Review)' },
  { id: 'budget.alert', zh: '預算警戒 / 超支 (Budget Alert)', en: 'Budget Alert', ja: '予算アラート (Budget Alert)' },
  { id: 'csv.imported', zh: 'CSV 匯入完成 (CSV Imported)', en: 'CSV Imported', ja: 'CSV取込完了 (CSV Imported)' },
];

export const SettingsPage: React.FC<SettingsPageProps> = ({
  settings,
  categories,
  appVersion,
  initialTab,
  onTabChange,
  onRefreshAll,
}) => {
  const { lang, setLang, t, tr } = useI18n();
  const [tab, setTabState] = useState<SettingsTab>(() => (initialTab as SettingsTab) || 'general');
  const [mobileShowMenu, setMobileShowMenu] = useState(!initialTab);
  const [msg, setMsg] = useState('');
  const toastTimerRef = useRef<number | null>(null);

  const setTab = (next: SettingsTab) => {
    setTabState(next);
    onTabChange?.(next);
  };

  useEffect(() => {
    if (initialTab && initialTab !== tab) {
      setTabState(initialTab as SettingsTab);
      setMobileShowMenu(false);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [initialTab]);

  useEffect(() => {
    return () => {
      if (toastTimerRef.current !== null) window.clearTimeout(toastTimerRef.current);
    };
  }, []);

  // General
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
  const [newCatName, setNewCatName] = useState('');
  const [newCatIcon, setNewCatIcon] = useState('🏷️');
  const [newCatColor, setNewCatColor] = useState('#10b981');
  const [newCatBudget, setNewCatBudget] = useState('');
  const [editingBudgetCatId, setEditingBudgetCatId] = useState<string | null>(null);
  const [editingBudgetVal, setEditingBudgetVal] = useState('');

  // LLM
  const [llm, setLLM] = useState(settings.llm);
  const [llmProviders, setLlmProviders] = useState<LLMProviderMeta[]>([]);
  const [dynamicModels, setDynamicModels] = useState<string[]>([]);
  const [customModelMode, setCustomModelMode] = useState(false);
  const [loadingModels, setLoadingModels] = useState(false);
  const [modelsError, setModelsError] = useState('');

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
  const [llmTestSample, setLlmTestSample] = useState('You spent 85.00 at Coffee Shop using Credit Card.');
  const [showAPIKey, setShowAPIKey] = useState(false);
  const [llmTestResult, setLlmTestResult] = useState<{
    ok: boolean;
    latency_ms: number;
    error?: string;
    result?: unknown;
  } | null>(null);

  // Dedup
  const [dedup, setDedup] = useState(settings.dedup);

  // Email / IMAP (Multi-Account)
  const [emailCfg, setEmailCfg] = useState(settings.email);
  const [senderWhitelistText, setSenderWhitelistText] = useState(
    (settings.email?.sender_whitelist || []).join(', '),
  );
  const [subjectKeywordsText, setSubjectKeywordsText] = useState(
    (settings.email?.subject_keywords || []).join(', '),
  );
  const [imapBusy, setImapBusy] = useState(false);
  const [busyAccountId, setBusyAccountId] = useState<string | null>(null);
  const [showAccountForm, setShowAccountForm] = useState(false);
  const [editingAccountId, setEditingAccountId] = useState<string | null>(null);
  const emptyAccountForm = () => ({
    id: '',
    name: '',
    host: 'imap.gmail.com',
    port: 993,
    username: '',
    password: '',
    folder: 'INBOX',
    enabled: true,
    senderWhitelist: '',
    subjectKeywords: '',
    presetId: 'gmail',
  });
  const [accForm, setAccForm] = useState(emptyAccountForm);
  const [imapFolders, setImapFolders] = useState<string[]>([]);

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
    merchant: '',
    tags: '',
    tx_type: '' as '' | TxType,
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
    min_amount: '',
    quiet_hours_start: '',
    quiet_hours_end: '',
    message_template: '',
    events: ['expense.recorded', 'event.skipped', 'event.needs_review', 'budget.alert'],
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
  const [reportFilterPeriod, setReportFilterPeriod] = useState<'daily' | 'weekly' | 'monthly' | 'custom'>('monthly');
  const [reportFromDate, setReportFromDate] = useState(() => {
    const d = new Date();
    d.setDate(1);
    return d.toISOString().slice(0, 10);
  });
  const [reportToDate, setReportToDate] = useState(() => new Date().toISOString().slice(0, 10));
  const [reportTag, setReportTag] = useState('');
  const [reportPM, setReportPM] = useState('');
  const [reportExcludeCats, setReportExcludeCats] = useState<string[]>([]);
  const [reportFilterUseAI, setReportFilterUseAI] = useState(false);

  useEffect(() => {
    setCurrency(settings.general.default_currency || 'USD');
    setTimezone(settings.general.timezone || 'UTC');
    setPmInput((settings.general.payment_methods || []).join(', '));
    setBillingStartDay(String(settings.general.billing_cycle_start_day || 1));
    setMonthlyBudget(String(settings.general.monthly_budget || 0));
    setBudgetAlertThreshold(String(settings.general.budget_alert_threshold ?? 80));
    setCommonTagsInput((settings.general.common_tags || []).join(', '));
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
    if (toastTimerRef.current !== null) {
      window.clearTimeout(toastTimerRef.current);
    }
    toastTimerRef.current = window.setTimeout(() => {
      setMsg('');
      toastTimerRef.current = null;
    }, 3500);
  };

  const applyPreset = async (preset: RegionPreset) => {
    setApplyingPreset(preset.id);
    try {
      await api.applyRegionPreset(preset.id, true);
      await loadRulesAndChannels();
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
    const payment_methods = pmInput
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
    const common_tags = commonTagsInput
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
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

  const moveCategory = async (index: number, delta: -1 | 1) => {
    const targetIdx = index + delta;
    if (targetIdx < 0 || targetIdx >= categories.length) return;
    const current = categories[index];
    const sibling = categories[targetIdx];
    const curOrder = current.sort_order ?? index + 1;
    const sibOrder = sibling.sort_order ?? targetIdx + 1;
    const nextCurOrder = curOrder === sibOrder ? targetIdx + 1 : sibOrder;
    const nextSibOrder = curOrder === sibOrder ? index + 1 : curOrder;
    await Promise.all([
      api.updateCategory(current.id, { ...current, sort_order: nextCurOrder }),
      api.updateCategory(sibling.id, { ...sibling, sort_order: nextSibOrder }),
    ]);
    onRefreshAll();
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
    flash(tr('✅ 已新增分類', '✅ Category added', '✅ カテゴリを追加しました'));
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
    flash(tr('✅ 已更新分類預算', '✅ Category budget updated', '✅ カテゴリ予算を更新しました'));
  };

  const removeCategory = async (id: string) => {
    if (!confirm(tr('確定刪除此分類？', 'Delete this category?', 'このカテゴリを削除しますか？'))) return;
    await api.deleteCategory(id);
    onRefreshAll();
  };

  const saveLLM = async (e: React.FormEvent) => {
    e.preventDefault();
    await api.updateLLMSettings(llm);
    onRefreshAll();
    flash(tr('✅ 已儲存 LLM 設定', '✅ LLM settings saved', '✅ LLM設定を保存しました'));
  };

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
    if (tab === 'llm') {
      fetchLLMModels(undefined, true);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tab, llm.provider]);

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

  const saveDedup = async (e: React.FormEvent) => {
    e.preventDefault();
    await api.updateDedupSettings(dedup);
    onRefreshAll();
    flash(tr('✅ 已儲存去重設定', '✅ Dedup settings saved', '✅ 重複検知設定を保存しました'));
  };

  const IMAP_PRESETS = [
    {
      id: 'gmail',
      label: 'Gmail',
      host: 'imap.gmail.com',
      port: 993,
      tip: tr(
        'Gmail 需開啟兩步驟驗證，並喺 Google 帳戶安全性建立 16 位「應用程式密碼 (App Password)」。',
        'Gmail requires 2-Step Verification and a 16-character Google App Password (not your login password).',
        'Gmail は2段階認証を有効にし、Google アカウントで16桁のアプリパスワードを作成して入力してください。',
      ),
    },
    {
      id: 'outlook',
      label: 'Outlook',
      host: 'outlook.office365.com',
      port: 993,
      tip: tr(
        'Outlook / Hotmail 建議使用 Microsoft 帳戶建立嘅應用程式密碼。',
        'Use a Microsoft App Password for Outlook / Hotmail IMAP access.',
        'Outlook / Hotmail は Microsoft アプリパスワードの使用を推奨します。',
      ),
    },
    {
      id: 'icloud',
      label: 'iCloud',
      host: 'imap.mail.me.com',
      port: 993,
      tip: tr(
        'iCloud 需於 appleid.apple.com 建立專用 App 密碼（App-Specific Password）。',
        'Generate an App-Specific Password at appleid.apple.com for iCloud Mail.',
        'iCloud は appleid.apple.com で App 用パスワードを生成してください。',
      ),
    },
    {
      id: 'yahoo',
      label: 'Yahoo',
      host: 'imap.mail.yahoo.com',
      port: 993,
      tip: tr(
        'Yahoo Mail 需喺帳號安全性頁面產生第三方應用程式密碼。',
        'Generate a third-party app password in Yahoo Account Security.',
        'Yahoo メールはセキュリティ設定でアプリパスワードを生成してください。',
      ),
    },
    {
      id: 'custom',
      label: tr('自訂 IMAP', 'Custom', 'カスタム'),
      host: '',
      port: 993,
      tip: tr(
        '輸入任何支援 TLS (Port 993) 嘅 IMAP 伺服器位址同帳號密碼。',
        'Enter any TLS-enabled IMAP server host, port (usually 993), and credentials.',
        'TLS 対応（通常ポート 993）の IMAP サーバー情報を入力してください。',
      ),
    },
  ];

  const imapAccounts: IMAPAccount[] = emailCfg?.accounts || [];

  const buildEmailPayload = (accountsOverride?: IMAPAccount[]) => ({
    ...emailCfg,
    accounts: accountsOverride ?? imapAccounts,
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
    flash(tr('✅ 已儲存 Email / IMAP 設定', '✅ Email / IMAP settings saved', '✅ メール / IMAP設定を保存しました'));
  };

  const openAddAccount = () => {
    setEditingAccountId(null);
    setAccForm(emptyAccountForm());
    setShowAccountForm(true);
  };

  const openEditAccount = (acc: IMAPAccount) => {
    const matchedPreset = IMAP_PRESETS.find((p) => p.host && p.host.toLowerCase() === acc.host.toLowerCase());
    setEditingAccountId(acc.id);
    setAccForm({
      id: acc.id,
      name: acc.name || acc.username || '',
      host: acc.host || '',
      port: acc.port || 993,
      username: acc.username || '',
      password: acc.password ? '***' : '',
      folder: acc.folder || 'INBOX',
      enabled: acc.enabled,
      senderWhitelist: (acc.sender_whitelist || []).join(', '),
      subjectKeywords: (acc.subject_keywords || []).join(', '),
      presetId: matchedPreset?.id || 'custom',
    });
    setShowAccountForm(true);
  };

  const submitAccountForm = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!accForm.host.trim() || !accForm.username.trim()) return;
    const nextAcc: IMAPAccount = {
      id: editingAccountId || `imap_${Date.now().toString(36)}`,
      name: accForm.name.trim() || accForm.username.trim(),
      enabled: accForm.enabled,
      host: accForm.host.trim(),
      port: Number(accForm.port) || 993,
      username: accForm.username.trim(),
      password: accForm.password,
      folder: accForm.folder.trim() || 'INBOX',
      sender_whitelist: accForm.senderWhitelist
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean),
      subject_keywords: accForm.subjectKeywords
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean),
    };
    const nextList = editingAccountId
      ? imapAccounts.map((a) => (a.id === editingAccountId ? { ...a, ...nextAcc } : a))
      : [...imapAccounts, nextAcc];
    await api.updateEmailSettings(buildEmailPayload(nextList));
    setShowAccountForm(false);
    setEditingAccountId(null);
    onRefreshAll();
    flash(
      editingAccountId
        ? tr('✅ 已更新 Email 信箱', '✅ Mailbox updated', '✅ メールボックスを更新しました')
        : tr('✅ 已新增 Email 信箱', '✅ Mailbox added', '✅ メールボックスを追加しました'),
    );
  };

  const toggleAccountEnabled = async (acc: IMAPAccount) => {
    const nextList = imapAccounts.map((a) => (a.id === acc.id ? { ...a, enabled: !a.enabled } : a));
    await api.updateEmailSettings(buildEmailPayload(nextList));
    onRefreshAll();
  };

  const deleteAccount = async (acc: IMAPAccount) => {
    if (!confirm(tr(`確定移除信箱「${acc.name}」？`, `Remove mailbox "${acc.name}"?`, `「${acc.name}」を削除しますか？`))) return;
    const nextList = imapAccounts.filter((a) => a.id !== acc.id);
    await api.updateEmailSettings(buildEmailPayload(nextList));
    onRefreshAll();
    flash(tr('🗑️ 已移除 Email 信箱', '🗑️ Mailbox removed', '🗑️ メールボックスを削除しました'));
  };

  const testIMAPAccount = async (acc: Partial<IMAPAccount>) => {
    setImapBusy(true);
    setBusyAccountId(acc.id || '__form__');
    try {
      const res = await api.testEmailIMAP(acc);
      if (res.folders && res.folders.length > 0) {
        setImapFolders(res.folders);
      }
      flash(
        tr(
          `✅ IMAP 連線成功！${res.folders?.length ? `偵測到 ${res.folders.length} 個資料夾` : ''}`,
          `✅ IMAP connected!${res.folders?.length ? ` Found ${res.folders.length} folders` : ''}`,
          `✅ IMAP接続成功！${res.folders?.length ? `${res.folders.length} フォルダ検出` : ''}`,
        ),
      );
    } catch (err) {
      flash(`${tr('❌ IMAP 連線失敗：', '❌ IMAP connection failed: ', '❌ IMAP接続失敗: ')}${err instanceof Error ? err.message : 'unknown'}`);
    } finally {
      setImapBusy(false);
      setBusyAccountId(null);
    }
  };

  const syncIMAPNow = async (accountId?: string, sinceDays?: number) => {
    setImapBusy(true);
    setBusyAccountId(accountId || '__all__');
    try {
      const res = await api.syncEmailNow(accountId, sinceDays);
      onRefreshAll();
      flash(
        tr(
          `✅ ${sinceDays ? `補拉最近 ${sinceDays} 天完成` : '同步完成'}，處理咗 ${res.processed} 封 Email`,
          `✅ ${sinceDays ? `Backfill (${sinceDays}d)` : 'Sync'} complete: processed ${res.processed} email(s)`,
          `✅ ${sinceDays ? `過去 ${sinceDays} 日間の再取得` : '同期'}完了：${res.processed} 件処理`,
        ),
      );
    } catch (err) {
      onRefreshAll();
      flash(`${tr('❌ 同步失敗：', '❌ Sync failed: ', '❌ 同期失敗: ')}${err instanceof Error ? err.message : 'unknown'}`);
    } finally {
      setImapBusy(false);
      setBusyAccountId(null);
    }
  };

  const addCSVProfile = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newCSV.name?.trim() || !newCSV.date_column?.trim() || !newCSV.amount_column?.trim()) return;
    if (editingCSVId) {
      await api.updateCSVProfile(editingCSVId, newCSV);
      setEditingCSVId(null);
      flash(tr('✅ 已更新 CSV Profile', '✅ CSV template updated', '✅ CSVテンプレートを更新しました'));
    } else {
      await api.createCSVProfile(newCSV);
      flash(tr('✅ 已新增 CSV Profile', '✅ CSV template added', '✅ CSVテンプレートを追加しました'));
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
    if (!confirm(tr('確定刪除此 CSV 範本？', 'Delete this CSV profile?', 'このCSVテンプレートを削除しますか？'))) return;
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
        merchant: newRule.merchant.trim() || undefined,
        tags: newRule.tags
          ? newRule.tags.split(',').map((s) => s.trim()).filter(Boolean)
          : undefined,
        tx_type: newRule.tx_type || undefined,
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
      flash(tr('✅ 已更新規則', '✅ Rule updated', '✅ ルールを更新しました'));
    } else {
      await api.createRule({
        ...payload,
        enabled: true,
      });
      flash(tr('✅ 已新增規則', '✅ Rule added', '✅ ルールを追加しました'));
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
      merchant: r.action?.merchant || '',
      tags: (r.action?.tags || []).join(', '),
      tx_type: (r.action?.tx_type || '') as '' | TxType,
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
      flash(`${tr('❌ 測試失敗：', '❌ Test failed: ', '❌ テスト失敗: ')}${(err as Error).message}`);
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
    flash(tr('✅ 已儲存日/週/月報排程設定', '✅ Report schedules saved', '✅ レポート設定を保存しました'));
  };

  const handlePreviewReport = async (period: 'daily' | 'weekly' | 'monthly') => {
    setReportBusy(true);
    try {
      const res = await api.previewReport(period, reportCfg[period].use_ai_summary);
      setReportPreview(res);
    } catch (err) {
      flash(`${tr('❌ 預覽失敗：', '❌ Preview failed: ', '❌ プレビュー失敗: ')}${err instanceof Error ? err.message : 'unknown'}`);
    } finally {
      setReportBusy(false);
    }
  };

  const resetReportTemplate = async () => {
    try {
      const res = await api.getDefaultReportTemplate();
      setReportCfg({ ...reportCfg, template: res.template });
      flash(tr('↩️ 已載入預設報告模板（記得按「儲存所有報告排程設定」）', '↩️ Default report template loaded (click Save to apply)', '↩️ デフォルトテンプレートを読み込みました（保存を押してください）'));
    } catch (err) {
      flash(`${tr('❌ 讀取預設模板失敗：', '❌ Failed to load template: ', '❌ 読込失敗: ')}${(err as Error).message}`);
    }
  };

  const saveRecurring = async (e: React.FormEvent) => {
    e.preventDefault();
    const amt = Number(newRec.amount);
    if (!newRec.name.trim() || !amt || amt <= 0) return;
    const nextRunDate = newRec.next_run_date || new Date().toISOString().slice(0, 10);
    const parsedDay = Number(nextRunDate.slice(8, 10));
    const derivedDayOfMonth =
      !Number.isNaN(parsedDay) && parsedDay >= 1 ? Math.min(28, parsedDay) : 1;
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
      day_of_month: derivedDayOfMonth,
      next_run_date: nextRunDate,
    };
    if (editingRecId) {
      const cur = recurringRules.find((x) => x.id === editingRecId);
      await api.updateRecurring(editingRecId, { ...payload, enabled: cur?.enabled ?? true });
      setEditingRecId(null);
      flash(tr('✅ 已更新固定帳單', '✅ Recurring rule updated', '✅ 定期取引を更新しました'));
    } else {
      await api.createRecurring({ ...payload, enabled: true });
      flash(tr('✅ 已新增固定帳單', '✅ Recurring rule added', '✅ 定期取引を追加しました'));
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
    flash(tr(`🔁 已執行到期固定帳單：新增 ${res.created_count} 筆交易`, `🔁 Ran due recurring rules: created ${res.created_count} transaction(s)`, `🔁 期限到来分を実行：${res.created_count} 件作成しました`));
  };

  const handleSendReportNow = async (period: 'daily' | 'weekly' | 'monthly') => {
    const chIds = reportCfg[period].channel_ids || [];
    if (chIds.length === 0) {
      flash(tr('❌ 請先為呢份報告揀選至少一個通知 Channel', '❌ Please select at least one notification target', '❌ 通知ターゲットを1つ以上選択してください'));
      return;
    }
    setReportBusy(true);
    try {
      await api.updateReportSettings(reportCfg);
      const res = await api.sendReportNow(period, chIds, reportCfg[period].use_ai_summary);
      setReportPreview(res);
      flash(tr('✅ 報告已發送到指定 Channel！', '✅ Report sent to selected targets!', '✅ レポートを送信しました！'));
    } catch (err) {
      flash(`${tr('❌ 發送失敗：', '❌ Send failed: ', '❌ 送信失敗: ')}${err instanceof Error ? err.message : 'unknown'}`);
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
      min_amount: form.min_amount ? Math.max(0, Number(form.min_amount) || 0) : undefined,
      quiet_hours_start: form.quiet_hours_start.trim() || undefined,
      quiet_hours_end: form.quiet_hours_end.trim() || undefined,
      message_template: form.message_template.trim() || undefined,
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
        flash(tr('✅ 已更新通知目標', '✅ Notification target updated', '✅ 通知ターゲットを更新しました'));
      } else {
        await api.createChannel({
          ...payload,
          enabled: true,
        });
        flash(tr('✅ 已新增通知目標', '✅ Notification target added', '✅ 通知ターゲットを追加しました'));
      }
      setNewChannel(emptyChannelForm(targetTypes[0]?.type || 'telegram'));
      await loadRulesAndChannels();
    } catch (err) {
      flash(`${tr('❌ 儲存失敗：', '❌ Save failed: ', '❌ 保存失敗: ')}${err instanceof Error ? err.message : 'unknown'}`);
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
      min_amount: ch.config?.min_amount ? String(ch.config.min_amount) : '',
      quiet_hours_start: ch.config?.quiet_hours_start || '',
      quiet_hours_end: ch.config?.quiet_hours_end || '',
      message_template: ch.config?.message_template || '',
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
      flash(tr('✅ 測試通知已發送！', '✅ Test notification sent!', '✅ テスト通知を送信しました！'));
    } catch (err) {
      flash(`${tr('❌ 發送失敗：', '❌ Send failed: ', '❌ 送信失敗: ')}${err instanceof Error ? err.message : 'unknown'}`);
    }
  };

  const deleteChannel = async (id: string) => {
    await api.deleteChannel(id);
    await loadRulesAndChannels();
  };

  const [dbBackupBusy, setDbBackupBusy] = useState(false);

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
      flash(tr('✅ 已匯入設定及規則', '✅ Settings and rules imported', '✅ 設定とルールをインポートしました'));
    } catch (err) {
      flash(`${tr('❌ 匯入失敗：', '❌ Import failed: ', '❌ インポート失敗: ')}${err instanceof Error ? err.message : 'invalid json'}`);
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
        <div
          className={`fixed bottom-20 md:bottom-6 right-4 z-50 max-w-sm px-4 py-2.5 rounded-xl bg-slate-900/95 backdrop-blur-md shadow-xl shadow-black/40 text-xs font-medium border ${
            msg.startsWith('❌')
              ? 'text-red-300 border-red-500/40'
              : 'text-emerald-300 border-emerald-500/40'
          }`}
        >
          {msg}
        </div>
      )}

      {/* Mobile Grouped Menu List (replaces dropdown) */}
      {mobileShowMenu && (
        <div className="lg:hidden space-y-4">
          {navGroups.map((group) => (
            <div key={group.groupLabel} className="space-y-1.5">
              <div className="px-1 text-[11px] font-semibold uppercase tracking-wider text-slate-500">
                {group.groupLabel}
              </div>
              <div className="rounded-2xl bg-slate-900 border border-slate-800 divide-y divide-slate-800/80 overflow-hidden">
                {group.items.map((item) => {
                  const Icon = item.icon;
                  const active = tab === item.id;
                  return (
                    <button
                      key={item.id}
                      type="button"
                      onClick={() => {
                        setTab(item.id);
                        setMobileShowMenu(false);
                      }}
                      className="w-full flex items-center justify-between px-4 py-3 text-sm font-medium text-left hover:bg-slate-800/50 active:bg-slate-800 transition"
                    >
                      <span className={`flex items-center gap-3 ${active ? 'text-emerald-300' : 'text-slate-200'}`}>
                        <span className={`w-8 h-8 rounded-xl flex items-center justify-center ${active ? 'bg-emerald-500/15 text-emerald-400' : 'bg-slate-800/80 text-slate-400'}`}>
                          <Icon className="w-4 h-4" />
                        </span>
                        <span>{item.label}</span>
                      </span>
                      <ChevronRight className="w-4 h-4 text-slate-500 shrink-0" />
                    </button>
                  );
                })}
              </div>
            </div>
          ))}
        </div>
      )}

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
                    onClick={() => {
                      setTab(item.id);
                      setMobileShowMenu(false);
                    }}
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
        <div className={`min-w-0 space-y-4 ${mobileShowMenu ? 'hidden lg:block' : 'block'}`}>
          {activeNavItem && (
            <>
              {/* Mobile Back Bar */}
              <div className="lg:hidden flex items-center justify-between gap-2 pb-2 border-b border-slate-800/80">
                <button
                  type="button"
                  onClick={() => setMobileShowMenu(true)}
                  className="inline-flex items-center gap-1.5 text-xs font-medium text-emerald-400 hover:text-emerald-300"
                >
                  <ArrowLeft className="w-4 h-4" />
                  {t('settings.title')}
                </button>
                <div className="flex items-center gap-1.5 text-sm font-semibold text-white">
                  <activeNavItem.icon className="w-4 h-4 text-emerald-400" />
                  <span>{activeNavItem.label}</span>
                </div>
              </div>
              {/* Desktop Section Header */}
              <div className="hidden lg:flex items-center gap-2 pb-1 border-b border-slate-800/80">
                <activeNavItem.icon className="w-4 h-4 text-emerald-400" />
                <h2 className="text-base font-semibold text-white">{activeNavItem.label}</h2>
              </div>
            </>
          )}

      {/* 1. General & Currency */}
      {tab === 'general' && (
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
      )}

      {/* 1b. Categories & Budgets */}
      {tab === 'categories' && (
        <div className="space-y-4">
          <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
            <h2 className="text-sm font-semibold text-white">{tr('支出分類與每月預算', 'Categories & Monthly Budgets', 'カテゴリ・月間予算')}</h2>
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
                placeholder={tr('分類名稱 (e.g. 咖啡)', 'Category name (e.g. Coffee)', 'カテゴリ名 (例: カフェ)')}
                value={newCatName}
                onChange={(e) => setNewCatName(e.target.value)}
                className="flex-1 min-w-36 px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <input
                type="number"
                placeholder={tr('月預算 (可留空)', 'Monthly budget (optional)', '月間予算 (任意)')}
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
                <Plus className="w-4 h-4" /> {tr('新增', 'Add', '追加')}
              </button>
            </form>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
              {categories.map((c, idx) => (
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
                          ({tr('預算', 'Budget', '予算')} {c.budget_monthly.toLocaleString()})
                        </span>
                      )}
                    </div>
                    <div className="flex items-center gap-1 shrink-0">
                      <button
                        type="button"
                        disabled={idx === 0}
                        aria-label="Move category up"
                        onClick={() => moveCategory(idx, -1)}
                        className="p-1 text-slate-500 hover:text-slate-200 disabled:opacity-30"
                      >
                        <ArrowUp className="w-3.5 h-3.5" />
                      </button>
                      <button
                        type="button"
                        disabled={idx === categories.length - 1}
                        aria-label="Move category down"
                        onClick={() => moveCategory(idx, 1)}
                        className="p-1 text-slate-500 hover:text-slate-200 disabled:opacity-30"
                      >
                        <ArrowDown className="w-3.5 h-3.5" />
                      </button>
                      <button
                        type="button"
                        onClick={() => startEditCategoryBudget(c)}
                        className="px-2 py-0.5 rounded text-[11px] bg-slate-800 text-slate-300 hover:text-white"
                      >
                        {tr('預算', 'Budget', '予算')}
                      </button>
                      <button
                        type="button"
                        aria-label="Delete category"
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
                        placeholder={tr('0 = 不設上限', '0 = No limit', '0 = 上限なし')}
                        className="flex-1 min-w-0 px-2 py-1 rounded-lg bg-slate-900 border border-slate-700 text-xs text-white"
                      />
                      <button
                        type="button"
                        onClick={() => saveCategoryBudget(c)}
                        className="px-2.5 py-1 rounded-lg bg-emerald-500 text-slate-950 font-semibold text-[11px] hover:bg-emerald-400"
                      >
                        {tr('儲存', 'Save', '保存')}
                      </button>
                      <button
                        type="button"
                        onClick={() => setEditingBudgetCatId(null)}
                        className="px-2 py-1 rounded-lg bg-slate-800 text-slate-300 text-[11px] hover:bg-slate-700"
                      >
                        {tr('取消', 'Cancel', 'キャンセル')}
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
                {editingRecId
                  ? tr('編輯固定週期帳單 / 收入', 'Edit Recurring Rule', '定期取引を編集')
                  : tr('新增固定週期帳單 / 定期收入', 'Add Recurring Bill / Income', '定期取引を追加')}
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
                    {tr('取消編輯', 'Cancel Edit', '編集をキャンセル')}
                  </button>
                )}
                <button
                  type="button"
                  onClick={runRecurringNow}
                  className="flex items-center gap-1 px-3 py-1.5 rounded-xl bg-sky-500/20 border border-sky-500/30 text-sky-300 text-xs font-semibold hover:bg-sky-500/30"
                >
                  <Play className="w-3.5 h-3.5" /> {tr('立即執行到期項目', 'Run Due Now', '期限到来分を今すぐ実行')}
                </button>
              </div>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
              <input
                type="text"
                placeholder={tr('名稱 (e.g. 租屋 / 訂閱服務 / 每月出糧)', 'Name (e.g. Rent / Subscription / Salary)', '名称 (例: 家賃 / サブスク / 給与)')}
                value={newRec.name}
                onChange={(e) => setNewRec({ ...newRec, name: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <select
                value={newRec.tx_type}
                onChange={(e) => setNewRec({ ...newRec, tx_type: e.target.value as TxType })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              >
                <option value="expense">{tr('💸 固定支出', '💸 Recurring Expense', '💸 定期支出')}</option>
                <option value="income">{tr('💵 固定收入', '💵 Recurring Income', '💵 定期収入')}</option>
                <option value="transfer">{tr('🔄 固定轉帳', '🔄 Recurring Transfer', '🔄 定期振替')}</option>
              </select>
              <input
                type="number"
                step="any"
                placeholder={`${tr('金額', 'Amount', '金額')} (${settings.general.default_currency || 'USD'})`}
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
                <option value="">{tr('選擇分類', 'Select category', 'カテゴリを選択')}</option>
                {categories.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.icon} {c.name}
                  </option>
                ))}
              </select>
              <input
                type="text"
                placeholder={tr('付款方式 (e.g. Credit Card)', 'Payment method (e.g. Credit Card)', '支払方法 (例: Credit Card)')}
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
                <option value="monthly">{tr('每月 (Monthly)', 'Monthly', '毎月')}</option>
                <option value="weekly">{tr('每週 (Weekly)', 'Weekly', '毎週')}</option>
                <option value="daily">{tr('每日 (Daily)', 'Daily', '毎日')}</option>
              </select>
              <input
                type="date"
                title={tr('下次執行日期', 'Next run date', '次回実行日')}
                value={newRec.next_run_date}
                onChange={(e) => setNewRec({ ...newRec, next_run_date: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              <input
                type="text"
                placeholder={tr('標籤 Tags（逗號分隔，例如 subscription, fixed）', 'Tags (comma-separated, e.g. subscription, fixed)', 'タグ（カンマ区切り）')}
                value={newRec.tags}
                onChange={(e) => setNewRec({ ...newRec, tags: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <input
                type="text"
                placeholder={tr('備註 (選填)', 'Note (optional)', 'メモ (任意)')}
                value={newRec.note}
                onChange={(e) => setNewRec({ ...newRec, note: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>

            <button
              type="submit"
              className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400"
            >
              {editingRecId ? tr('儲存固定帳單修改', 'Save Recurring Rule', '定期取引を更新') : tr('新增固定帳單', 'Add Recurring Rule', '定期取引を追加')}
            </button>
          </form>

          <div className="rounded-2xl bg-slate-900 border border-slate-800 divide-y divide-slate-800">
            {recurringRules.length === 0 ? (
              <div className="p-6 text-center text-xs text-slate-500">{tr('尚未設定任何固定週期帳單', 'No recurring rules configured yet', '定期取引はまだ設定されていません')}</div>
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
                        {r.frequency} · {tr('下次', 'Next', '次回')} {r.next_run_date}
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
                      title={tr('編輯', 'Edit', '編集')}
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
                      {r.enabled ? tr('啟用中', 'Enabled', '有効') : tr('已停用', 'Disabled', '無効')}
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
                {editingRuleId
                  ? tr('編輯過濾 / 自動分類規則', 'Edit Filter / Categorize Rule', 'ルールを編集')
                  : tr('新增過濾 / 自動分類規則', 'Add Filter / Categorize Rule', 'フィルタ・自動分類ルールを追加')}
              </h2>
              {editingRuleId && (
                <button
                  type="button"
                  onClick={cancelEditRule}
                  className="text-xs text-slate-400 hover:text-white"
                >
                  {tr('取消編輯', 'Cancel Edit', '編集をキャンセル')}
                </button>
              )}
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
              <input
                type="text"
                placeholder={tr('規則名稱 (e.g. 廣告通知過濾)', 'Rule name (e.g. Promo Filter)', 'ルール名 (例: 広告フィルタ)')}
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
                <option value="keyword_blacklist">{tr('關鍵字黑名單 (命中即 Skip)', 'Keyword Blacklist (Skip on match)', 'キーワードブラックリスト (スキップ)')}</option>
                <option value="app_whitelist">{tr('App 白名單 (只處理命中 App)', 'App Whitelist (Allow only)', 'アプリホワイトリスト')}</option>
                <option value="app_blacklist">{tr('App 黑名單 (忽略 App)', 'App Blacklist (Ignore app)', 'アプリブラックリスト')}</option>
                <option value="categorize">{tr('自動分類 (匹配商戶/原文)', 'Auto-Categorize (Merchant / Text)', '自動分類 (店舗/本文)')}</option>
              </select>
              <div className="flex gap-2">
                <select
                  value={newRule.scope}
                  onChange={(e) =>
                    setNewRule({ ...newRule, scope: e.target.value as typeof newRule.scope })
                  }
                  className="flex-1 px-2.5 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                >
                  <option value="all">{tr('全部來源', 'All Sources', '全ソース')}</option>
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
                  <option value="contains">{tr('包含 (Contains)', 'Contains', '含む (Contains)')}</option>
                  <option value="regex">{tr('正則 (Regex)', 'Regex', '正規表現 (Regex)')}</option>
                  <option value="exact">{tr('完全一致 (Exact)', 'Exact', '完全一致 (Exact)')}</option>
                </select>
              </div>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              <input
                type="text"
                placeholder={tr('匹配 Pattern (e.g. coupon|promo|優惠 或 Coffee Shop)', 'Match pattern (e.g. coupon|promo or Coffee Shop)', 'パターン (例: coupon|promo や Coffee Shop)')}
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
                  <option value="">{tr('選擇目標分類', 'Select target category', '対象カテゴリを選択')}</option>
                  {categories.map((c) => (
                    <option key={c.id} value={c.id}>
                      {c.icon} {c.name}
                    </option>
                  ))}
                </select>
              ) : (
                <input
                  type="text"
                  placeholder={tr('Skip 原因備註（可留空）', 'Skip reason note (optional)', 'スキップ理由メモ (任意)')}
                  value={newRule.reason}
                  onChange={(e) => setNewRule({ ...newRule, reason: e.target.value })}
                  className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                />
              )}
            </div>

            {newRule.rule_type === 'categorize' && (
              <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
                <input
                  type="text"
                  placeholder={tr('商戶改名正規化（選填）', 'Normalize merchant name (optional)', '店舗名を正規化（任意）')}
                  value={newRule.merchant}
                  onChange={(e) => setNewRule({ ...newRule, merchant: e.target.value })}
                  className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
                />
                <input
                  type="text"
                  placeholder={tr('自動標籤（逗號分隔，選填）', 'Auto tags (comma-separated)', '自動タグ（カンマ区切り）')}
                  value={newRule.tags}
                  onChange={(e) => setNewRule({ ...newRule, tags: e.target.value })}
                  className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
                />
                <select
                  value={newRule.tx_type}
                  onChange={(e) => setNewRule({ ...newRule, tx_type: e.target.value as '' | TxType })}
                  className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
                >
                  <option value="">{tr('不改交易類型 (預設)', 'Keep tx_type (default)', '種別を変更しない')}</option>
                  <option value="expense">{t('tx.type.expense')}</option>
                  <option value="income">{t('tx.type.income')}</option>
                  <option value="refund">{t('tx.type.refund')}</option>
                  <option value="transfer">{t('tx.type.transfer')}</option>
                </select>
              </div>
            )}

            <div className="flex items-center gap-2">
              <button
                type="submit"
                className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400"
              >
                {editingRuleId ? tr('儲存規則修改', 'Save Rule Changes', 'ルールを更新') : tr('新增規則', 'Add Rule', 'ルールを追加')}
              </button>
              {editingRuleId && (
                <button
                  type="button"
                  onClick={cancelEditRule}
                  className="px-3 py-2 rounded-xl bg-slate-800 text-slate-300 text-xs hover:bg-slate-700"
                >
                  {tr('取消', 'Cancel', 'キャンセル')}
                </button>
              )}
            </div>
          </form>

          {/* Rule Tester (Dry-Run) */}
          <details className="group p-4 rounded-2xl bg-slate-900 border border-slate-800">
            <summary className="cursor-pointer list-none flex items-center justify-between">
              <h3 className="text-sm font-semibold text-white">{tr('規則測試器 (Dry-Run)', 'Rule Tester (Dry-Run)', 'ルールテスター (Dry-Run)')}</h3>
              <div className="flex items-center gap-1.5 text-[11px] text-slate-400">
                <span>{tr('模擬通知 / Email，唔會寫入記帳', 'Simulate notification / email without saving', '保存せずに通知・メールをテスト')}</span>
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
                <option value="push">{tr('Push 來源', 'Push', 'Push')}</option>
                <option value="email">{tr('Email 來源', 'Email', 'Email')}</option>
                <option value="all">{tr('全部來源', 'All', 'すべて')}</option>
              </select>
              <input
                type="text"
                placeholder={tr('App 名稱 / 寄件者 (e.g. BankApp 或 alerts@bank.com)', 'App name / Sender (e.g. BankApp)', 'アプリ名 / 差出人')}
                value={ruleTestInput.app_name}
                onChange={(e) => setRuleTestInput({ ...ruleTestInput, app_name: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <input
                type="text"
                placeholder={tr('商戶名稱 (選填)', 'Merchant (optional)', '店舗名 (任意)')}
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
                {ruleTesting ? tr('測試中...', 'Testing...', 'テスト中...') : tr('測試匹配', 'Test Match', 'テスト実行')}
              </button>
            </div>
            <input
              type="text"
              placeholder={tr('輸入測試原文 / 通知內容 (e.g. Paid 85.00 at Coffee Shop)', 'Sample notification text (e.g. Paid 85.00 at Coffee Shop)', 'テスト通知本文を入力')}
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
                  {tr('結果：', 'Result: ', '結果: ')}
                  {!ruleTestResult.prefilter_skipped
                    ? tr('✅ 放行處理 (Allowed)', '✅ Allowed', '✅ 通過 (Allowed)')
                    : tr('⛔ 被過濾略過 (Skipped)', '⛔ Skipped by filter', '⛔ スキップ (Skipped)')}
                </div>
                {ruleTestResult.skip_reason && <div>{tr('命中 / 略過原因：', 'Reason: ', '理由: ')}{ruleTestResult.skip_reason}</div>}
                {ruleTestResult.matched_categorize && (
                  <div>
                    {tr('自動分類：', 'Auto-category: ', '自動分類: ')}
                    {ruleTestResult.category_name ||
                      categories.find((c) => c.id === ruleTestResult.category_id)?.name ||
                      ruleTestResult.category_id ||
                      tr('(未指定)', '(None)', '(未指定)')}
                  </div>
                )}
                {ruleTestResult.payment_method && (
                  <div>{tr('覆寫付款方式：', 'Override payment method: ', '支払方法上書き: ')}{ruleTestResult.payment_method}</div>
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
                    title={tr('編輯規則', 'Edit rule', 'ルールを編集')}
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
                    {r.enabled ? tr('啟用中', 'Enabled', '有効') : tr('已停用', 'Disabled', '無効')}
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
                  setLLM({
                    ...llm,
                    provider: nextId,
                    model: '',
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
              <div className="flex items-center justify-between gap-2 mb-1">
                <label className="block text-xs text-slate-400">
                  {tr('Model 模型', 'Model', 'モデル')}
                  {dynamicModels.length > 0 && (
                    <span className="ml-1.5 text-[10px] text-emerald-400">
                      ({dynamicModels.length})
                    </span>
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
                    {modelsError && (
                      <div className="text-[11px] text-amber-300 break-all">{modelsError}</div>
                    )}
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
              onChange={(e) =>
                setLLM({ ...llm, confidence_threshold: Number(e.target.value) })
              }
              className="w-full accent-emerald-500"
            />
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
              onClick={() => setTab('prompts')}
              className="inline-flex items-center gap-1.5 text-emerald-300 hover:text-emerald-200 font-medium"
            >
              <Sparkles className="w-3.5 h-3.5" />
              {tr('前往 AI Prompt 管理 →', 'Open AI Prompts →', 'AI プロンプト管理へ →')}
            </button>
          </div>

          {/* LLM Connection Tester */}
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
                    ? tr(`✅ LLM 回應成功（耗時 ${llmTestResult.latency_ms} ms）`, `✅ LLM responded (${llmTestResult.latency_ms} ms)`, `✅ LLM 応答成功 (${llmTestResult.latency_ms} ms)`)
                    : tr(`❌ LLM 連線或解析失敗（耗時 ${llmTestResult.latency_ms} ms）`, `❌ LLM connection or parse failed (${llmTestResult.latency_ms} ms)`, `❌ LLM 接続または解析に失敗 (${llmTestResult.latency_ms} ms)`)}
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
      )}

      {/* 3b. AI Prompt Management (dedicated page) */}
      {tab === 'prompts' && (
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

          {/* Prompt 1: Expense Extraction */}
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

          {/* Prompt 2: Report Commentary */}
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

          {/* Prompt 3: CSV Batch Categorization */}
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
              {tr('儲存 Prompt 設定', 'Save Prompts', 'プロンプトを保存')}
            </button>
          </div>
        </form>
      )}

      {/* Email / IMAP (Multi-Account) */}
      {tab === 'email' && emailCfg && (
        <div className="space-y-4">
          {/* Top Summary & Actions Bar */}
          <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 flex flex-wrap items-center justify-between gap-3">
            <div>
              <div className="text-sm font-semibold text-white">
                {tr('監控中嘅 Email 信箱', 'Monitored Email Mailboxes', '監視中のメールボックス')}
              </div>
              <div className="text-xs text-slate-400 mt-0.5">
                {tr(
                  `已啟用 ${imapAccounts.filter((a) => a.enabled).length} / ${imapAccounts.length} 個信箱 · 每 ${emailCfg.poll_interval_minutes || 5} 分鐘自動檢查`,
                  `${imapAccounts.filter((a) => a.enabled).length} of ${imapAccounts.length} active · checks every ${emailCfg.poll_interval_minutes || 5} min`,
                  `有効 ${imapAccounts.filter((a) => a.enabled).length} / ${imapAccounts.length} 件 · ${emailCfg.poll_interval_minutes || 5} 分ごとに自動チェック`,
                )}
              </div>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              {imapAccounts.some((a) => a.enabled) && (
                <button
                  type="button"
                  disabled={imapBusy}
                  onClick={() => syncIMAPNow()}
                  className="flex items-center gap-1.5 px-3 py-2 rounded-xl bg-sky-500/20 border border-sky-500/30 text-sky-300 text-xs font-semibold hover:bg-sky-500/30 disabled:opacity-50"
                >
                  <RefreshCw className={`w-3.5 h-3.5 ${busyAccountId === '__all__' ? 'animate-spin' : ''}`} />
                  {busyAccountId === '__all__'
                    ? tr('同步中...', 'Syncing...', '同期中...')
                    : tr('立即全部同步', 'Sync All Now', 'すべて今すぐ同期')}
                </button>
              )}
              <button
                type="button"
                onClick={openAddAccount}
                className="flex items-center gap-1.5 px-3.5 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400"
              >
                <Plus className="w-3.5 h-3.5" />
                {tr('新增信箱', 'Add Mailbox', 'メールボックス追加')}
              </button>
            </div>
          </div>

          {/* Add / Edit Mailbox Form */}
          {showAccountForm && (
            <form
              onSubmit={submitAccountForm}
              className="p-4 rounded-2xl bg-slate-900 border border-emerald-500/40 space-y-3.5"
            >
              <div className="flex items-center justify-between gap-2">
                <h3 className="text-sm font-semibold text-emerald-300">
                  {editingAccountId
                    ? tr('編輯 Email 信箱', 'Edit Mailbox', 'メールボックスを編集')
                    : tr('新增 Email 信箱', 'Add New Mailbox', '新しいメールボックスを追加')}
                </h3>
                <button
                  type="button"
                  onClick={() => {
                    setShowAccountForm(false);
                    setEditingAccountId(null);
                  }}
                  className="text-xs text-slate-400 hover:text-white"
                >
                  {tr('取消', 'Cancel', 'キャンセル')}
                </button>
              </div>

              {/* Provider Quick Presets */}
              <div className="space-y-1.5">
                <div className="text-xs text-slate-400">
                  {tr('一鍵揀選電郵服務商（自動填寫 Host / Port）', 'Select Email Provider (auto-fills host & port)', 'プロバイダーを選択（ホスト・ポート自動入力）')}
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {IMAP_PRESETS.map((p) => {
                    const active = accForm.presetId === p.id;
                    return (
                      <button
                        key={p.id}
                        type="button"
                        onClick={() =>
                          setAccForm({
                            ...accForm,
                            presetId: p.id,
                            host: p.host || accForm.host,
                            port: p.port,
                          })
                        }
                        className={`px-3 py-1.5 rounded-xl text-xs font-medium border transition ${
                          active
                            ? 'bg-emerald-500/20 border-emerald-500 text-emerald-300'
                            : 'bg-slate-950 border-slate-800 text-slate-300 hover:border-slate-700'
                        }`}
                      >
                        {p.label}
                      </button>
                    );
                  })}
                </div>
                {(() => {
                  const activePreset = IMAP_PRESETS.find((p) => p.id === accForm.presetId);
                  return activePreset ? (
                    <div className="text-[11px] text-sky-300/90 bg-sky-500/10 border border-sky-500/20 px-3 py-2 rounded-xl">
                      💡 {activePreset.tip}
                    </div>
                  ) : null;
                })()}
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                <div>
                  <label className="block text-xs text-slate-400 mb-1">
                    {tr('信箱顯示名稱', 'Display Name', '表示名')}
                  </label>
                  <input
                    type="text"
                    placeholder={tr('例如：個人 Gmail / 銀行專用信箱', 'e.g. Personal Gmail / Bank Alerts', '例：個人 Gmail / 銀行通知用')}
                    value={accForm.name}
                    onChange={(e) => setAccForm({ ...accForm, name: e.target.value })}
                    className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                  />
                </div>
                <div>
                  <label className="block text-xs text-slate-400 mb-1">
                    {tr('監控資料夾 / Gmail Label', 'Folder / Gmail Label', 'フォルダ / Gmail ラベル')}
                  </label>
                  <input
                    type="text"
                    placeholder="INBOX"
                    value={accForm.folder}
                    onChange={(e) => setAccForm({ ...accForm, folder: e.target.value })}
                    className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                  />
                  {imapFolders.length > 0 && (
                    <div className="flex flex-wrap gap-1 mt-1.5 max-h-20 overflow-y-auto">
                      {imapFolders.map((f) => (
                        <button
                          key={f}
                          type="button"
                          onClick={() => setAccForm({ ...accForm, folder: f })}
                          className={`px-2 py-0.5 rounded-lg text-[11px] border transition ${
                            accForm.folder === f
                              ? 'bg-emerald-500/20 border-emerald-500/40 text-emerald-300'
                              : 'bg-slate-950 border-slate-800 text-slate-400 hover:text-white'
                          }`}
                        >
                          {f}
                        </button>
                      ))}
                    </div>
                  )}
                </div>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
                <div className="sm:col-span-2">
                  <label className="block text-xs text-slate-400 mb-1">IMAP Host *</label>
                  <input
                    type="text"
                    required
                    placeholder="imap.gmail.com"
                    value={accForm.host}
                    onChange={(e) => setAccForm({ ...accForm, host: e.target.value })}
                    className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                  />
                </div>
                <div>
                  <label className="block text-xs text-slate-400 mb-1">Port (TLS)</label>
                  <input
                    type="number"
                    value={accForm.port}
                    onChange={(e) => setAccForm({ ...accForm, port: Number(e.target.value) })}
                    className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                  />
                </div>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                <div>
                  <label className="block text-xs text-slate-400 mb-1">
                    {tr('Email 帳號 *', 'Email Address / Username *', 'メールアドレス *')}
                  </label>
                  <input
                    type="text"
                    required
                    placeholder="yourname@gmail.com"
                    value={accForm.username}
                    onChange={(e) => setAccForm({ ...accForm, username: e.target.value })}
                    className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                  />
                </div>
                <div>
                  <label className="block text-xs text-slate-400 mb-1">
                    {tr('應用程式密碼 (App Password)', 'App Password', 'アプリパスワード')}
                  </label>
                  <input
                    type="password"
                    placeholder={
                      editingAccountId
                        ? tr('留空或維持 *** 表示沿用原有密碼', 'Leave as *** to keep existing password', '変更しない場合はそのまま')
                        : tr('輸入 App Password（留空則用 IMAP_PASSWORD）', 'Enter App Password (or IMAP_PASSWORD env)', 'アプリパスワードを入力')
                    }
                    value={accForm.password}
                    onChange={(e) => setAccForm({ ...accForm, password: e.target.value })}
                    className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                  />
                </div>
              </div>

              {/* Optional per-mailbox filter overrides */}
              <details className="group pt-2 border-t border-slate-800/80">
                <summary className="cursor-pointer list-none flex items-center justify-between text-xs text-slate-400 hover:text-slate-200">
                  <span>{tr('進階：覆寫此信箱專屬過濾條件（留空則沿用全域過濾）', 'Advanced: Per-mailbox filter overrides (blank = inherit global)', '詳細：このメールボックス専用のフィルタ設定（空欄＝共通設定）')}</span>
                  <ChevronDown className="w-3.5 h-3.5 transition-transform group-open:rotate-180" />
                </summary>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5 mt-2.5">
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">
                      {tr('專屬寄件人白名單（逗號分隔）', 'Sender Whitelist Override', '差出人ホワイトリスト上書き')}
                    </label>
                    <input
                      type="text"
                      placeholder="alerts@bank.com, card-alerts"
                      value={accForm.senderWhitelist}
                      onChange={(e) => setAccForm({ ...accForm, senderWhitelist: e.target.value })}
                      className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
                    />
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">
                      {tr('專屬主旨關鍵字（逗號分隔）', 'Subject Keywords Override', '件名キーワード上書き')}
                    </label>
                    <input
                      type="text"
                      placeholder="receipt, payment, transaction"
                      value={accForm.subjectKeywords}
                      onChange={(e) => setAccForm({ ...accForm, subjectKeywords: e.target.value })}
                      className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
                    />
                  </div>
                </div>
              </details>

              <label className="flex items-center gap-2 text-xs text-emerald-300 font-medium">
                <input
                  type="checkbox"
                  checked={accForm.enabled}
                  onChange={(e) => setAccForm({ ...accForm, enabled: e.target.checked })}
                />
                {tr('啟用此信箱背景自動檢查', 'Enable background polling for this mailbox', 'このメールボックスの自動取得を有効化')}
              </label>

              <div className="flex flex-wrap gap-2 pt-1">
                <button
                  type="submit"
                  className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400"
                >
                  {editingAccountId ? tr('儲存信箱修改', 'Save Mailbox', '保存') : tr('加入信箱', 'Add Mailbox', '追加')}
                </button>
                <button
                  type="button"
                  disabled={imapBusy || !accForm.host.trim() || !accForm.username.trim()}
                  onClick={() =>
                    testIMAPAccount({
                      id: editingAccountId || undefined,
                      host: accForm.host.trim(),
                      port: Number(accForm.port) || 993,
                      username: accForm.username.trim(),
                      password: accForm.password,
                      folder: accForm.folder.trim() || 'INBOX',
                    })
                  }
                  className="px-3.5 py-2 rounded-xl bg-slate-800 text-sky-300 text-xs font-medium hover:bg-slate-700 disabled:opacity-50"
                >
                  {busyAccountId === '__form__' ? tr('測試中...', 'Testing...', 'テスト中...') : tr('測試連線', 'Test Connection', '接続テスト')}
                </button>
              </div>
            </form>
          )}

          {/* Mailbox Cards List */}
          {imapAccounts.length === 0 ? (
            <div className="p-8 rounded-2xl bg-slate-900 border border-dashed border-slate-800 text-center space-y-3">
              <div className="w-10 h-10 mx-auto rounded-2xl bg-slate-800/80 flex items-center justify-center text-slate-400">
                <Mail className="w-5 h-5" />
              </div>
              <div>
                <div className="text-sm font-semibold text-white">
                  {tr('尚未新增任何 Email 信箱', 'No Email Mailboxes Connected', 'メールボックスが未設定です')}
                </div>
                <p className="text-xs text-slate-400 mt-1 max-w-md mx-auto">
                  {tr(
                    '可同時連接多個 Gmail / Outlook / iCloud / 自訂 IMAP 信箱，背景自動檢查銀行與信用卡消費電郵並交由 AI 記帳。',
                    'Connect one or more Gmail, Outlook, iCloud, or custom IMAP mailboxes to automatically detect receipts and bank alerts with AI.',
                    'Gmail・Outlook・iCloud・IMAP メールボックスを複数登録して、領収書や利用通知メールを自動でAI記帳できます。',
                  )}
                </p>
              </div>
              <button
                type="button"
                onClick={openAddAccount}
                className="inline-flex items-center gap-1.5 px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400"
              >
                <Plus className="w-4 h-4" />
                {tr('新增第一個信箱', 'Connect First Mailbox', '最初のメールボックスを追加')}
              </button>
            </div>
          ) : (
            <div className="space-y-2.5">
              {imapAccounts.map((acc) => {
                const hasError = Boolean(acc.last_error);
                const isBusy = busyAccountId === acc.id;
                return (
                  <div
                    key={acc.id}
                    className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-2.5"
                  >
                    <div className="flex flex-wrap items-start justify-between gap-2.5">
                      <div className="min-w-0 space-y-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="text-sm font-semibold text-white truncate">{acc.name}</span>
                          <span className="px-2 py-0.5 rounded-md bg-slate-800 text-[11px] font-mono text-slate-300">
                            {acc.folder || 'INBOX'}
                          </span>
                          {!acc.enabled ? (
                            <span className="px-2 py-0.5 rounded-full bg-slate-800 text-slate-400 text-[11px] font-medium">
                              {tr('已停用', 'Paused', '停止中')}
                            </span>
                          ) : hasError ? (
                            <span className="px-2 py-0.5 rounded-full bg-red-500/15 text-red-300 border border-red-500/30 text-[11px] font-medium">
                              {tr('連線錯誤', 'Error', 'エラー')}
                            </span>
                          ) : acc.last_sync_at ? (
                            <span className="px-2 py-0.5 rounded-full bg-emerald-500/15 text-emerald-300 border border-emerald-500/30 text-[11px] font-medium">
                              {tr('同步正常', 'Healthy', '正常')}
                            </span>
                          ) : (
                            <span className="px-2 py-0.5 rounded-full bg-sky-500/15 text-sky-300 border border-sky-500/30 text-[11px] font-medium">
                              {tr('等待首次同步', 'Pending sync', '初同期待ち')}
                            </span>
                          )}
                        </div>
                        <div className="text-xs text-slate-400 flex flex-wrap items-center gap-x-2 gap-y-0.5">
                          <span className="font-mono text-slate-300">{acc.username}</span>
                          <span>· {acc.host}:{acc.port || 993}</span>
                          {acc.last_sync_at && (
                            <span>
                              · {tr('上次同步', 'Last sync', '最終同期')}: {new Date(acc.last_sync_at).toLocaleString()}
                            </span>
                          )}
                        </div>
                        {((acc.sender_whitelist && acc.sender_whitelist.length > 0) ||
                          (acc.subject_keywords && acc.subject_keywords.length > 0)) && (
                          <div className="text-[11px] text-sky-300/80">
                            {tr('已套用此信箱專屬過濾規則', 'Using custom per-mailbox filters', '専用フィルタ適用中')}
                          </div>
                        )}
                      </div>

                      <div className="flex flex-wrap items-center gap-1.5 shrink-0">
                        <button
                          type="button"
                          disabled={imapBusy}
                          onClick={() => testIMAPAccount(acc)}
                          className="px-2.5 py-1.5 rounded-lg bg-slate-800 text-slate-200 hover:bg-slate-700 text-xs font-medium disabled:opacity-50"
                        >
                          {tr('測試', 'Test', 'テスト')}
                        </button>
                        <button
                          type="button"
                          disabled={imapBusy}
                          onClick={() => syncIMAPNow(acc.id)}
                          className="flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-sky-500/20 text-sky-300 hover:bg-sky-500/30 text-xs font-medium disabled:opacity-50"
                        >
                          <RefreshCw className={`w-3 h-3 ${isBusy ? 'animate-spin' : ''}`} />
                          {isBusy ? tr('同步中', 'Syncing', '同期中') : tr('同步', 'Sync', '同期')}
                        </button>
                        <button
                          type="button"
                          disabled={imapBusy}
                          onClick={() => syncIMAPNow(acc.id, 14)}
                          title={tr('重新掃描最近 14 天電郵（自動去重）', 'Backfill last 14 days (deduped)', '過去14日間を再スキャン')}
                          className="px-2 py-1.5 rounded-lg bg-slate-800 text-slate-300 hover:text-emerald-300 text-xs font-medium disabled:opacity-50"
                        >
                          {tr('補拉14天', '14d', '14日')}
                        </button>
                        <button
                          type="button"
                          disabled={imapBusy}
                          onClick={() => syncIMAPNow(acc.id, 30)}
                          title={tr('重新掃描最近 30 天電郵（自動去重）', 'Backfill last 30 days (deduped)', '過去30日間を再スキャン')}
                          className="px-2 py-1.5 rounded-lg bg-slate-800 text-slate-300 hover:text-emerald-300 text-xs font-medium disabled:opacity-50"
                        >
                          {tr('30天', '30d', '30日')}
                        </button>
                        <button
                          type="button"
                          onClick={() => toggleAccountEnabled(acc)}
                          className={`px-2.5 py-1.5 rounded-lg text-xs font-medium ${
                            acc.enabled
                              ? 'bg-emerald-500/20 text-emerald-300'
                              : 'bg-slate-800 text-slate-500'
                          }`}
                        >
                          {acc.enabled ? tr('啟用', 'On', '有効') : tr('停用', 'Off', '無効')}
                        </button>
                        <button
                          type="button"
                          onClick={() => openEditAccount(acc)}
                          title={tr('編輯信箱', 'Edit mailbox', '編集')}
                          className="p-1.5 text-slate-400 hover:text-emerald-300"
                        >
                          <Pencil className="w-4 h-4" />
                        </button>
                        <button
                          type="button"
                          onClick={() => deleteAccount(acc)}
                          title={tr('移除信箱', 'Remove mailbox', '削除')}
                          className="p-1.5 text-slate-500 hover:text-red-400"
                        >
                          <Trash2 className="w-4 h-4" />
                        </button>
                      </div>
                    </div>

                    {hasError && (
                      <div className="px-3 py-2 rounded-xl bg-red-500/10 border border-red-500/25 text-xs text-red-300 break-all">
                        {tr('錯誤：', 'Error: ', 'エラー: ')}{acc.last_error}
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          )}

          {/* Global Polling & Default Filters */}
          <form
            onSubmit={saveEmail}
            className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3"
          >
            <h3 className="text-sm font-semibold text-white">
              {tr('全域輪詢與電郵過濾設定', 'Global Polling & Filter Rules', '共通ポーリング・フィルタ設定')}
            </h3>
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
              <div>
                <label className="block text-xs text-slate-400 mb-1">
                  {tr('輪詢間隔（分鐘）', 'Poll Interval (minutes)', 'チェック間隔（分）')}
                </label>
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
              <div className="sm:col-span-2">
                <label className="block text-xs text-slate-400 mb-1">
                  {tr('全域寄件人白名單（逗號分隔，留空＝全部允許）', 'Global Sender Whitelist (comma-separated, blank = allow all)', '共通差出人ホワイトリスト（空欄＝すべて許可）')}
                </label>
                <input
                  type="text"
                  placeholder="alerts@bank.com, card-notify, billing@merchant.com"
                  value={senderWhitelistText}
                  onChange={(e) => setSenderWhitelistText(e.target.value)}
                  className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                />
              </div>
            </div>
            <div>
              <label className="block text-xs text-slate-400 mb-1">
                {tr('全域主旨關鍵字過濾（逗號分隔，留空＝不限主旨）', 'Global Subject Keywords (comma-separated, blank = all)', '共通件名キーワード（空欄＝制限なし）')}
              </label>
              <input
                type="text"
                placeholder="receipt, payment, transaction"
                value={subjectKeywordsText}
                onChange={(e) => setSubjectKeywordsText(e.target.value)}
                className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>
            <button
              type="submit"
              className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400"
            >
              {tr('儲存全域電郵設定', 'Save Global Email Settings', '共通設定を保存')}
            </button>
          </form>

          {/* Collapsible Inbound Webhook */}
          <details className="group p-4 rounded-2xl bg-slate-900 border border-slate-800 text-xs text-slate-300">
            <summary className="cursor-pointer list-none flex items-center justify-between gap-2 font-semibold text-white">
              <span>{tr('進階：Inbound Webhook (POST /api/v1/ingest/email)', 'Advanced: Inbound Webhook (POST /api/v1/ingest/email)', '詳細：Inbound Webhook (POST /api/v1/ingest/email)')}</span>
              <ChevronDown className="w-4 h-4 text-slate-400 transition-transform group-open:rotate-180" />
            </summary>
            <div className="text-slate-400 mt-2.5 space-y-2">
              <p>
                {tr(
                  '唔想喺伺服器存 IMAP 密碼的話，可以用 Gmail Apps Script 或 Cloudflare Email Worker 將新信件 POST 到以下端點（需帶 X-API-Key Header）：',
                  'Prefer not to store IMAP credentials? Forward emails via Gmail Apps Script or Cloudflare Email Worker to this endpoint (with X-API-Key header):',
                  'IMAPパスワードを保存したくない場合は、Gmail Apps Script 等から以下へ POST できます（X-API-Key ヘッダー必須）:',
                )}
              </p>
              <div className="flex gap-2">
                <code className="flex-1 p-2 rounded-lg bg-slate-950 text-emerald-300 font-mono truncate">
                  {window.location.origin}/api/v1/ingest/email
                </code>
                <button
                  type="button"
                  onClick={() => {
                    navigator.clipboard.writeText(`${window.location.origin}/api/v1/ingest/email`);
                    flash(tr('已複製 Email Webhook URL', 'Copied Email Webhook URL', 'Webhook URL をコピーしました'));
                  }}
                  className="px-3 py-1.5 rounded-lg bg-slate-800 text-slate-200 hover:bg-slate-700 inline-flex items-center gap-1 shrink-0"
                >
                  <Copy className="w-3.5 h-3.5" /> {tr('複製', 'Copy', 'コピー')}
                </button>
              </div>
            </div>
          </details>
        </div>
      )}

      {/* CSV Profiles (dedicated tab) */}
      {tab === 'csv' && (
        <div className="space-y-4">
          <div className="p-3 rounded-xl bg-sky-500/10 border border-sky-500/25 text-xs text-sky-200">
            {tr(
              '💡 喺「CSV 匯入」頁直接上傳任何 CSV 檔案已經會自動識別欄位（日期 / 商戶 / 金額）；只有當你需要固定覆寫特定銀行嘅跳過行數、編碼或付款方式時，先需要喺呢度建立自訂範本。',
              '💡 Uploading any CSV on the CSV Import page already auto-detects columns (date / merchant / amount). Only create custom templates here if you need fixed skip rows, encoding, or payment method overrides.',
              '💡 CSV取込ページでは列（日付・店舗・金額）を自動検出します。固定のスキップ行数や文字コードを指定したい場合のみテンプレートを作成してください。',
            )}
          </div>
          <form
            onSubmit={addCSVProfile}
            className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3"
          >
            <div className="flex items-center justify-between gap-2">
              <h2 className="text-sm font-semibold text-white">
                {editingCSVId ? tr('編輯 CSV Profile', 'Edit CSV Template', 'CSVテンプレートを編集') : tr('新增自訂 CSV 格式 (Profile)', 'Add Custom CSV Template', 'カスタムCSVテンプレートを追加')}
              </h2>
              {editingCSVId && (
                <button
                  type="button"
                  onClick={cancelEditCSVProfile}
                  className="text-xs text-slate-400 hover:text-white"
                >
                  {tr('取消編輯', 'Cancel Edit', '編集をキャンセル')}
                </button>
              )}
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
              <input
                type="text"
                placeholder={tr('格式名稱 (e.g. 銀行 / 信用卡 CSV)', 'Template name (e.g. Bank / Card CSV)', 'テンプレート名 (例: 銀行・カード CSV)')}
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
                <option value="auto">{tr('編碼自動偵測 (UTF-8 / Shift-JIS)', 'Auto-detect encoding (UTF-8 / Shift-JIS)', '文字コード自動検出')}</option>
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
                <option value="positive_expense">{tr('正數代表支出', 'Positive = Expense', '正数＝支出')}</option>
                <option value="negative_expense">{tr('負數代表支出', 'Negative = Expense', '負数＝支出')}</option>
              </select>
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
              <input
                type="text"
                placeholder={tr('日期欄名或索引 (e.g. Date 或 0)', 'Date column name or index (e.g. Date or 0)', '日付列名またはインデックス')}
                value={newCSV.date_column || ''}
                onChange={(e) => setNewCSV({ ...newCSV, date_column: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <input
                type="text"
                placeholder={tr('商戶欄名或索引 (e.g. Merchant 或 1)', 'Merchant column name or index (e.g. Merchant or 1)', '店舗列名またはインデックス')}
                value={newCSV.merchant_column || ''}
                onChange={(e) => setNewCSV({ ...newCSV, merchant_column: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <input
                type="text"
                placeholder={tr('金額欄名或索引 (e.g. Amount 或 2)', 'Amount column name or index (e.g. Amount or 2)', '金額列名またはインデックス')}
                value={newCSV.amount_column || ''}
                onChange={(e) => setNewCSV({ ...newCSV, amount_column: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-4 gap-2.5">
              <input
                type="text"
                placeholder={tr('類型欄名 (可留空)', 'Type column (optional)', '種別列 (任意)')}
                value={newCSV.type_column || ''}
                onChange={(e) => setNewCSV({ ...newCSV, type_column: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <input
                type="text"
                placeholder={tr('有效支出類型 (e.g. Debit / Payment)', 'Expense type values (e.g. Debit)', '支出とみなす種別値')}
                value={newCSV.expense_type_values || ''}
                onChange={(e) => setNewCSV({ ...newCSV, expense_type_values: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <input
                type="text"
                placeholder={tr('付款方式 (e.g. Credit Card)', 'Payment method (e.g. Credit Card)', '支払方法')}
                value={newCSV.payment_method || ''}
                onChange={(e) => setNewCSV({ ...newCSV, payment_method: e.target.value })}
                className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
              <input
                type="number"
                min={0}
                placeholder={tr('跳過開頭行數', 'Skip top rows', '先頭スキップ行数')}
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
                {editingCSVId ? tr('儲存 Profile 修改', 'Save Template', 'テンプレートを更新') : tr('新增 CSV Profile', 'Add CSV Template', 'テンプレートを追加')}
              </button>
              {editingCSVId && (
                <button
                  type="button"
                  onClick={cancelEditCSVProfile}
                  className="px-3 py-2 rounded-xl bg-slate-800 text-slate-300 text-xs hover:bg-slate-700"
                >
                  {tr('取消', 'Cancel', 'キャンセル')}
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
                    {tr('日期', 'Date', '日付')}: {p.date_column} · {tr('商戶', 'Merchant', '店舗')}: {p.merchant_column} · {tr('金額', 'Amount', '金額')}: {p.amount_column} ·{' '}
                    {p.encoding} · {p.payment_method || p.currency}
                  </div>
                </div>
                <div className="flex items-center gap-1 shrink-0">
                  <button
                    onClick={() => startEditCSVProfile(p)}
                    title={tr('編輯 Profile', 'Edit template', '編集')}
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
          <h2 className="text-sm font-semibold text-white">{tr('跨來源去重偵測參數', 'Cross-Source Deduplication', 'クロスソース重複検知設定')}</h2>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-xs text-slate-400 mb-1">{tr('Push / Email 去重時間窗（分鐘）', 'Push / Email Dedup Window (minutes)', 'Push / メール重複判定ウィンドウ（分）')}</label>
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
              <label className="block text-xs text-slate-400 mb-1">{tr('CSV 對數日期容差（日）', 'CSV Reconcile Date Tolerance (days)', 'CSV照合の日付許容範囲（日）')}</label>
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
            {tr('啟用同金額同貨幣時間窗內自動判定重覆', 'Auto-detect duplicates with same amount & currency within window', '時間枠内の同額・同通貨を自動で重複判定する')}
          </label>
          <button
            type="submit"
            className="px-4 py-2 rounded-xl bg-emerald-500 hover:bg-emerald-400 text-slate-950 font-semibold text-xs transition"
          >
            {tr('儲存去重設定', 'Save Dedup Settings', '重複検知設定を保存')}
          </button>
        </form>
      )}

      {/* Reports */}
      {tab === 'reports' && (
        <div className="space-y-4">
          <form onSubmit={saveReports} className="space-y-4">
            {(
              [
                {
                  key: 'daily',
                  title: tr('📅 日報 (Daily Report)', '📅 Daily Report', '📅 日次レポート'),
                  desc: tr('每日定時總結當日支出同對比昨日', 'Daily spending summary compared with yesterday', '当日の支出と前日比を毎日まとめて通知'),
                },
                {
                  key: 'weekly',
                  title: tr('📆 週報 (Weekly Report)', '📆 Weekly Report', '📆 週次レポート'),
                  desc: tr('每週特定日子總結過去 7 日支出趨勢', 'Weekly 7-day spending trend summary', '過去7日間の支出トレンドを毎週通知'),
                },
                {
                  key: 'monthly',
                  title: tr('📊 月報 (Monthly Report + AI 點評)', '📊 Monthly Report + AI Insights', '📊 月次レポート + AIコメント'),
                  desc: tr('每月總結上月/本月消費、預算比例及常用商戶', 'Monthly totals, budget usage, and top merchants', '月間合計・予算消化率・頻出店舗をまとめ通知'),
                },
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
                      {tr('啟用自動發送', 'Enable schedule', '自動送信を有効化')}
                    </label>
                  </div>

                  <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
                    <div>
                      <label className="block text-xs text-slate-400 mb-1">{tr('發送時間', 'Send Time', '送信時刻')}</label>
                      <input
                        type="time"
                        value={cfg.time || '22:00'}
                        onChange={(e) => updateCfg({ time: e.target.value })}
                        className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                      />
                    </div>
                    {key === 'weekly' && (
                      <div>
                        <label className="block text-xs text-slate-400 mb-1">{tr('星期幾', 'Day of Week', '曜日')}</label>
                        <select
                          value={cfg.day_of_week}
                          onChange={(e) => updateCfg({ day_of_week: Number(e.target.value) })}
                          className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
                        >
                          <option value={0}>{tr('星期日', 'Sunday', '日曜日')}</option>
                          <option value={1}>{tr('星期一', 'Monday', '月曜日')}</option>
                          <option value={2}>{tr('星期二', 'Tuesday', '火曜日')}</option>
                          <option value={3}>{tr('星期三', 'Wednesday', '水曜日')}</option>
                          <option value={4}>{tr('星期四', 'Thursday', '木曜日')}</option>
                          <option value={5}>{tr('星期五', 'Friday', '金曜日')}</option>
                          <option value={6}>{tr('星期六', 'Saturday', '土曜日')}</option>
                        </select>
                      </div>
                    )}
                    {key === 'monthly' && (
                      <div>
                        <label className="block text-xs text-slate-400 mb-1">{tr('每月幾號 (1-28)', 'Day of Month (1-28)', '毎月の日付 (1-28)')}</label>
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
                        {tr('加入 AI 消費點評', 'Include AI commentary', 'AIコメントを含める')}
                      </label>
                    </div>
                  </div>

                  {/* Per-report Notification Target Picker */}
                  <div>
                    <div className="text-xs text-slate-400 mb-1.5">
                      {tr(
                        '選擇發送到邊個通知目標（可為日報 / 週報 / 月報分別揀唔同目標，例如 Telegram / Email / Discord / Slack）：',
                        'Select notification targets for this report (each report can use different targets):',
                        'このレポートの送信先ターゲットを選択:',
                      )}
                    </div>
                    {channels.length === 0 ? (
                      <div className="flex items-center gap-2 text-xs text-amber-300">
                        <span>{tr('尚未設定任何通知目標。', 'No notification targets configured yet.', '通知ターゲットが未設定です。')}</span>
                        <button
                          type="button"
                          onClick={() => setTab('notify')}
                          className="underline text-emerald-300 hover:text-emerald-200"
                        >
                          {tr('立即去新增通知目標 →', 'Add a target now →', '通知ターゲットを追加 →')}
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
                                {!ch.enabled && (
                                  <span className="ml-1 text-amber-400">
                                    ({tr('已停用', 'Disabled', '無効')})
                                  </span>
                                )}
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
                      {tr('預覽報告', 'Preview Report', 'プレビュー')}
                    </button>
                    <button
                      type="button"
                      disabled={reportBusy}
                      onClick={() => handleSendReportNow(key)}
                      className="px-3 py-1.5 rounded-xl bg-sky-500/20 text-sky-300 hover:bg-sky-500/30 text-xs font-medium"
                    >
                      {tr('立即發送', 'Send Now', '今すぐ送信')}
                    </button>
                  </div>
                </div>
              );
            })}

            {/* Editable Report Message Template */}
            <details className="group p-4 rounded-2xl bg-slate-900 border border-slate-800">
              <summary className="cursor-pointer list-none flex items-center justify-between gap-2">
                <h3 className="text-sm font-semibold text-white">{tr('進階：自訂報告排版模板 (Report Template)', 'Advanced: Custom Report Template', '詳細：カスタムレポートテンプレート')}</h3>
                <ChevronDown className="w-4 h-4 text-slate-400 transition-transform group-open:rotate-180" />
              </summary>
              <div className="space-y-2.5 mt-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <p className="text-[11px] text-slate-400">
                  {tr('可用佔位符：', 'Placeholders: ', 'プレースホルダー: ')}
                  <code className="text-emerald-300">{'{{total_amount}}'}</code>,{' '}
                  <code className="text-emerald-300">{'{{currency}}'}</code>,{' '}
                  <code className="text-emerald-300">{'{{transaction_count}}'}</code>,{' '}
                  <code className="text-emerald-300">{'{{budget_line}}'}</code>,{' '}
                  <code className="text-emerald-300">{'{{pace_line}}'}</code>,{' '}
                  <code className="text-emerald-300">{'{{income_line}}'}</code>,{' '}
                  <code className="text-emerald-300">{'{{refund_line}}'}</code>,{' '}
                  <code className="text-emerald-300">{'{{delta_line}}'}</code>,{' '}
                  <code className="text-emerald-300">{'{{top_categories_block}}'}</code>,{' '}
                  <code className="text-emerald-300">{'{{top_transactions_block}}'}</code>,{' '}
                  <code className="text-emerald-300">{'{{payment_methods_block}}'}</code>,{' '}
                  <code className="text-emerald-300">{'{{top_tags_block}}'}</code>,{' '}
                  <code className="text-emerald-300">{'{{top_merchants_block}}'}</code>,{' '}
                  <code className="text-emerald-300">{'{{ai_summary_block}}'}</code>
                </p>
                <button
                  type="button"
                  onClick={resetReportTemplate}
                  className="flex items-center gap-1.5 px-3 py-1.5 rounded-xl bg-slate-800 text-slate-200 text-xs hover:bg-slate-700"
                >
                  <RotateCcw className="w-3.5 h-3.5" /> {tr('重設預設模板', 'Reset Default Template', 'デフォルトに戻す')}
                </button>
              </div>
              <textarea
                rows={7}
                placeholder={tr('留空即使用系統預設報告排版...', 'Leave blank to use default report template...', '空欄時はデフォルトテンプレートを使用...')}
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
              {tr('儲存所有報告排程設定', 'Save Report Schedules', 'レポート設定を保存')}
            </button>
          </form>

          {/* Custom & Filtered Report Generator */}
          <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
            <h3 className="text-sm font-semibold text-white">
              {tr('即時篩選 / 自訂區間報告產生器', 'Custom & Filtered Report Generator', 'カスタム・条件指定レポート生成')}
            </h3>
            <div className="grid grid-cols-1 sm:grid-cols-4 gap-2.5">
              <div>
                <label className="block text-[11px] text-slate-400 mb-1">{tr('期間', 'Period', '期間')}</label>
                <select
                  value={reportFilterPeriod}
                  onChange={(e) => setReportFilterPeriod(e.target.value as 'daily' | 'weekly' | 'monthly' | 'custom')}
                  className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
                >
                  <option value="daily">{tr('日報 (今日)', 'Daily (Today)', '日報 (今日)')}</option>
                  <option value="weekly">{tr('週報 (近 7 日)', 'Weekly (7 days)', '週報 (7日間)')}</option>
                  <option value="monthly">{tr('月報 (本週期)', 'Monthly (Cycle)', '月報 (今期)')}</option>
                  <option value="custom">{tr('自訂日期區間', 'Custom Date Range', 'カスタム期間')}</option>
                </select>
              </div>
              <div>
                <label className="block text-[11px] text-slate-400 mb-1">{tr('篩選標籤 (Tag)', 'Filter by Tag', 'タグ絞込')}</label>
                <input
                  type="text"
                  placeholder="e.g. travel"
                  value={reportTag}
                  onChange={(e) => setReportTag(e.target.value)}
                  className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
                />
              </div>
              <div>
                <label className="block text-[11px] text-slate-400 mb-1">{tr('篩選付款方式', 'Payment Method', '支払方法')}</label>
                <select
                  value={reportPM}
                  onChange={(e) => setReportPM(e.target.value)}
                  className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
                >
                  <option value="">{tr('全部付款方式', 'All Payment Methods', 'すべての支払方法')}</option>
                  {(settings.general.payment_methods || []).map((pm) => (
                    <option key={pm} value={pm}>
                      {pm}
                    </option>
                  ))}
                </select>
              </div>
              <div className="flex items-end">
                <label className="flex items-center gap-2 text-xs text-slate-300 pb-2">
                  <input
                    type="checkbox"
                    checked={reportFilterUseAI}
                    onChange={(e) => setReportFilterUseAI(e.target.checked)}
                  />
                  {tr('附 AI 點評', 'Include AI Summary', 'AIコメント付')}
                </label>
              </div>
            </div>

            {reportFilterPeriod === 'custom' && (
              <div className="grid grid-cols-2 gap-2.5">
                <div>
                  <label className="block text-[11px] text-slate-400 mb-1">{tr('開始日期', 'From Date', '開始日')}</label>
                  <input
                    type="date"
                    value={reportFromDate}
                    onChange={(e) => setReportFromDate(e.target.value)}
                    className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
                  />
                </div>
                <div>
                  <label className="block text-[11px] text-slate-400 mb-1">{tr('結束日期', 'To Date', '終了日')}</label>
                  <input
                    type="date"
                    value={reportToDate}
                    onChange={(e) => setReportToDate(e.target.value)}
                    className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
                  />
                </div>
              </div>
            )}

            {categories.length > 0 && (
              <div>
                <div className="text-[11px] text-slate-400 mb-1.5">
                  {tr('排除分類（點擊切換，例如排除固定租金）：', 'Exclude Categories (click to toggle):', '除外カテゴリ（クリックで切替）:')}
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {categories.map((c) => {
                    const excluded = reportExcludeCats.includes(c.id);
                    return (
                      <button
                        key={c.id}
                        type="button"
                        onClick={() =>
                          setReportExcludeCats((prev) =>
                            excluded ? prev.filter((id) => id !== c.id) : [...prev, c.id],
                          )
                        }
                        className={`px-2.5 py-1 rounded-full text-xs border transition ${
                          excluded
                            ? 'bg-red-500/15 border-red-500/40 text-red-300 line-through'
                            : 'bg-slate-950 border-slate-800 text-slate-300 hover:border-slate-700'
                        }`}
                      >
                        {c.icon} {c.name}
                      </button>
                    );
                  })}
                </div>
              </div>
            )}

            <div className="flex flex-wrap gap-2 pt-1">
              <button
                type="button"
                disabled={reportBusy}
                onClick={async () => {
                  setReportBusy(true);
                  try {
                    const filters = {
                      from_date: reportFilterPeriod === 'custom' ? reportFromDate : undefined,
                      to_date: reportFilterPeriod === 'custom' ? reportToDate : undefined,
                      tag: reportTag.trim() || undefined,
                      payment_method: reportPM || undefined,
                      exclude_categories: reportExcludeCats.length > 0 ? reportExcludeCats : undefined,
                    };
                    const data = await api.previewReport(reportFilterPeriod, reportFilterUseAI, filters);
                    setReportPreview(data);
                  } catch (err) {
                    flash(`${tr('❌ 生成失敗：', '❌ Preview failed: ', '❌ 生成失敗: ')}${(err as Error).message}`);
                  } finally {
                    setReportBusy(false);
                  }
                }}
                className="px-3.5 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400 disabled:opacity-50"
              >
                {tr('生成預覽報告', 'Generate Preview', 'プレビュー生成')}
              </button>
              <button
                type="button"
                disabled={reportBusy}
                onClick={async () => {
                  setReportBusy(true);
                  try {
                    const filters = {
                      from_date: reportFilterPeriod === 'custom' ? reportFromDate : undefined,
                      to_date: reportFilterPeriod === 'custom' ? reportToDate : undefined,
                      tag: reportTag.trim() || undefined,
                      payment_method: reportPM || undefined,
                      exclude_categories: reportExcludeCats.length > 0 ? reportExcludeCats : undefined,
                    };
                    const defaultCh = reportCfg.monthly.channel_ids?.length
                      ? reportCfg.monthly.channel_ids
                      : channels.filter((c) => c.enabled).map((c) => c.id);
                    const data = await api.sendReportNow(reportFilterPeriod, defaultCh, reportFilterUseAI, filters);
                    setReportPreview(data);
                    flash(tr('✅ 自訂報告已發送！', '✅ Custom report sent!', '✅ カスタムレポートを送信しました！'));
                  } catch (err) {
                    flash(`${tr('❌ 發送失敗：', '❌ Send failed: ', '❌ 送信失敗: ')}${(err as Error).message}`);
                  } finally {
                    setReportBusy(false);
                  }
                }}
                className="px-3.5 py-2 rounded-xl bg-sky-500/20 text-sky-300 border border-sky-500/30 hover:bg-sky-500/30 text-xs font-medium disabled:opacity-50"
              >
                {tr('發送到通知目標', 'Send to Targets', 'ターゲットへ送信')}
              </button>
            </div>
          </div>

          {reportPreview && (
            <ReportCard
              report={reportPreview}
              onCopied={() => flash(tr('✅ 已複製報告內容', '✅ Report copied', '✅ レポートをコピーしました'))}
            />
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
                {editingChannelId ? tr('編輯通知目標 (Notification Target)', 'Edit Notification Target', '通知ターゲットを編集') : tr('新增通知目標 (Notification Target)', 'Add Notification Target', '通知ターゲットを追加')}
              </h2>
              {editingChannelId && (
                <button
                  type="button"
                  onClick={cancelEditChannel}
                  className="text-xs text-slate-400 hover:text-white"
                >
                  {tr('取消編輯', 'Cancel Edit', '編集をキャンセル')}
                </button>
              )}
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              <input
                type="text"
                placeholder={tr('目標名稱 (e.g. 個人 Telegram / 每月報告 Email)', 'Target name (e.g. Personal Telegram / Monthly Email)', 'ターゲット名 (例: 個人Telegram)')}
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
                    {tr(ev.zh, ev.en, ev.ja)}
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
              {tr('黑名單規則自動 Skip 靜音（只通知 LLM Skip，避免廣告推播洗版）', 'Mute blacklist rule skips (only notify on LLM skips to reduce noise)', 'ブラックリストによるスキップ通知をミュート')}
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
                {tr('啟用雙向互動 Bot（通知附帶「改分類 / 刪除 / 補記」按鈕，且可直接傳訊息記數及查 /today /week /month）', 'Enable interactive Telegram Bot (inline action buttons + natural-language quick entry & /today /week /month)', '双方向インタラクティブBotを有効化（インラインボタン・テキスト記帳・コマンド対応）')}
              </label>
            )}

            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2 pt-1">
              <div>
                <label className="block text-[11px] text-slate-400 mb-1">
                  {tr('最低通知金額 (0 = 全部)', 'Min Amount (0 = All)', '最小通知金額 (0 = 全て)')}
                </label>
                <input
                  type="number"
                  min={0}
                  step="any"
                  placeholder="0"
                  value={newChannel.min_amount}
                  onChange={(e) => setNewChannel({ ...newChannel, min_amount: e.target.value })}
                  className="w-full px-3 py-1.5 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
                />
              </div>
              <div>
                <label className="block text-[11px] text-slate-400 mb-1">
                  {tr('靜音開始 (HH:MM)', 'Quiet Hours Start', 'おやすみ開始 (HH:MM)')}
                </label>
                <input
                  type="time"
                  value={newChannel.quiet_hours_start}
                  onChange={(e) => setNewChannel({ ...newChannel, quiet_hours_start: e.target.value })}
                  className="w-full px-3 py-1.5 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
                />
              </div>
              <div>
                <label className="block text-[11px] text-slate-400 mb-1">
                  {tr('靜音結束 (HH:MM)', 'Quiet Hours End', 'おやすみ終了 (HH:MM)')}
                </label>
                <input
                  type="time"
                  value={newChannel.quiet_hours_end}
                  onChange={(e) => setNewChannel({ ...newChannel, quiet_hours_end: e.target.value })}
                  className="w-full px-3 py-1.5 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
                />
              </div>
            </div>

            <div>
              <label className="block text-[11px] text-slate-400 mb-1">
                {tr(
                  '自訂即時通知範本（選填，留空用預設；可用 {{merchant}} {{amount}} {{currency}} {{category}} {{payment_method}} {{tx_type}}）',
                  'Custom Notification Template (optional; supports {{merchant}} {{amount}} {{currency}} {{category}} {{payment_method}} {{tx_type}})',
                  '通知テンプレート（任意・空欄はデフォルト；{{merchant}} {{amount}} {{currency}} {{category}} 等が使用可）',
                )}
              </label>
              <textarea
                rows={2}
                placeholder="{{category_icon}} {{merchant}} · {{amount}} {{currency}} ({{payment_method}})"
                value={newChannel.message_template}
                onChange={(e) => setNewChannel({ ...newChannel, message_template: e.target.value })}
                className="w-full px-3 py-1.5 rounded-xl bg-slate-950 border border-slate-700 text-xs font-mono text-slate-200"
              />
            </div>

            <div className="flex items-center gap-2">
              <button
                type="submit"
                className="px-4 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs hover:bg-emerald-400"
              >
                {editingChannelId ? tr('儲存 Channel 修改', 'Save Target Changes', 'ターゲットを更新') : tr('新增通知 Channel', 'Add Notification Target', '通知ターゲットを追加')}
              </button>
              {editingChannelId && (
                <button
                  type="button"
                  onClick={cancelEditChannel}
                  className="px-3 py-2 rounded-xl bg-slate-800 text-slate-300 text-xs hover:bg-slate-700"
                >
                  {tr('取消', 'Cancel', 'キャンセル')}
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
                    {tr('訂閱：', 'Events: ', '購読イベント: ')}{ch.events.join(', ')}
                    {ch.config.ignore_rule_skips ? tr(' · 黑名單 Skip 靜音', ' · Rule skips muted', ' · ルールスキップ消音') : ''}
                    {ch.type === 'telegram' && ch.config.interactive_bot ? tr(' · 🤖 雙向互動 Bot', ' · 🤖 Interactive Bot', ' · 🤖 対話Bot') : ''}
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    onClick={() => startEditChannel(ch)}
                    title={tr('編輯 Channel', 'Edit target', '編集')}
                    className="p-1.5 text-slate-400 hover:text-emerald-300"
                  >
                    <Pencil className="w-4 h-4" />
                  </button>
                  <button
                    onClick={() => testChannel(ch.id)}
                    className="px-2.5 py-1 rounded-lg bg-sky-500/20 text-sky-300 text-xs font-medium"
                  >
                    {tr('測試發送', 'Test', 'テスト送信')}
                  </button>
                  <button
                    onClick={() => toggleChannel(ch)}
                    className={`px-2.5 py-1 rounded-lg text-xs font-medium ${
                      ch.enabled
                        ? 'bg-emerald-500/20 text-emerald-300'
                        : 'bg-slate-800 text-slate-500'
                    }`}
                  >
                    {ch.enabled ? tr('● 已啟用', '● Enabled', '● 有効') : tr('○ 已停用', '○ Disabled', '○ 無効')}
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
      )}
        </div>
      </div>
    </div>
  );
};
