export interface Category {
  id: string;
  name: string;
  icon: string;
  color: string;
  budget_monthly: number;
  sort_order: number;
  created_at?: string;
}

export type TxType = 'expense' | 'income' | 'refund' | 'transfer';

export interface Transaction {
  id: string;
  tx_type?: TxType;
  amount: number;
  currency: string;
  merchant: string;
  branch?: string;
  category_id: string;
  category_name?: string;
  category_icon?: string;
  category_color?: string;
  payment_method: string;
  occurred_at: string;
  source: string;
  is_reconciled: boolean;
  tags?: string[];
  note: string;
  created_at: string;
  updated_at: string;
}

export type RawEventStatus = 'pending' | 'recorded' | 'skipped' | 'duplicate' | 'reconciled' | 'needs_review';

export interface RawEvent {
  id: string;
  source: string;
  app_name: string;
  raw_payload: string;
  dedup_hash: string;
  status: RawEventStatus;
  llm_provider: string;
  llm_result_json: string;
  skip_reason: string;
  confidence: number;
  transaction_id?: string | null;
  created_at: string;
  processed_at?: string | null;
}

export interface RuleAction {
  category_id?: string;
  payment_method?: string;
  merchant?: string;
  tags?: string[];
  tx_type?: TxType;
  reason?: string;
}

export interface Rule {
  id: string;
  name: string;
  scope: 'push' | 'email' | 'all';
  rule_type: 'keyword_blacklist' | 'app_whitelist' | 'app_blacklist' | 'categorize';
  pattern: string;
  match_type: 'contains' | 'exact' | 'regex';
  action: RuleAction;
  priority: number;
  enabled: boolean;
  created_at?: string;
}

export interface NotificationFieldSpec {
  key: string;
  label: string;
  type: 'text' | 'password' | 'url' | 'number' | 'email' | 'textarea';
  placeholder?: string;
  required?: boolean;
  default?: string;
}

export interface NotificationTargetMeta {
  type: string;
  name: string;
  description: string;
  fields: NotificationFieldSpec[];
}

export interface ChannelConfig {
  bot_token?: string;
  chat_id?: string;
  url?: string;
  secret?: string;
  payload_template?: string;
  smtp_host?: string;
  smtp_port?: number;
  smtp_username?: string;
  smtp_password?: string;
  from_email?: string;
  to_email?: string;
  params?: Record<string, string>;
  ignore_rule_skips?: boolean;
  interactive_bot?: boolean;
  min_amount?: number;
  quiet_hours_start?: string;
  quiet_hours_end?: string;
  message_template?: string;
}

export interface NotificationChannel {
  id: string;
  name: string;
  type: string;
  config: ChannelConfig;
  events: string[];
  enabled: boolean;
  created_at?: string;
}

export interface GeneralSettings {
  default_currency: string;
  timezone: string;
  payment_methods: string[];
  billing_cycle_start_day?: number;
  monthly_budget?: number;
  budget_alert_threshold?: number;
  common_tags?: string[];
}

export interface LLMProviderMeta {
  id: string;
  name: string;
  description: string;
  default_model: string;
  models?: string[];
  env_var?: string;
  requires_api_key: boolean;
  supports_base_url: boolean;
}

export interface LLMSettings {
  provider: string;
  model: string;
  api_key: string;
  base_url: string;
  fallback_enabled?: boolean;
  fallback_provider?: string;
  fallback_model?: string;
  fallback_api_key?: string;
  fallback_base_url?: string;
  confidence_threshold: number;
  custom_instructions: string;
  extraction_system_prompt: string;
  report_system_prompt: string;
  csv_categorize_system_prompt: string;
  csv_detect_system_prompt: string;
}

export interface DedupSettings {
  push_email_window_minutes: number;
  csv_window_days: number;
  enable_fuzzy_merchant: boolean;
  event_retention_days?: number;
}

export interface SecuritySettings {
  api_key: string;
}

export interface IMAPAccount {
  id: string;
  name: string;
  enabled: boolean;
  host: string;
  port: number;
  username: string;
  password: string;
  folder: string;
  sender_whitelist?: string[];
  subject_keywords?: string[];
  uid_validity?: number;
  last_uid?: number;
  last_sync_at?: string;
  last_error?: string;
}

export interface EmailSettings {
  accounts?: IMAPAccount[];
  poll_interval_minutes: number;
  sender_whitelist: string[];
  subject_keywords: string[];
  imap_enabled: boolean;
  imap_host: string;
  imap_port: number;
  imap_username: string;
  imap_password: string;
  imap_folder: string;
  last_uid: number;
  last_sync_at?: string;
  last_error?: string;
}

export interface CSVProfile {
  id: string;
  name: string;
  encoding: 'auto' | 'utf-8' | 'shift-jis';
  delimiter: string;
  skip_rows: number;
  date_column: string;
  merchant_column: string;
  amount_column: string;
  type_column: string;
  expense_type_values: string;
  currency: string;
  payment_method: string;
  sign_mode: 'positive_expense' | 'negative_expense';
  created_at?: string;
}

export type CSVRowStatus = 'new' | 'reconciled' | 'possible_duplicate' | 'skipped';
export type CSVActionType = 'import_new' | 'reconcile' | 'skip';

export interface CSVPreviewRow {
  row_number: number;
  date_raw: string;
  occurred_at: string;
  merchant: string;
  branch?: string;
  tx_type?: TxType;
  amount: number;
  currency: string;
  payment_method: string;
  category_id: string;
  tags?: string[];
  status: CSVRowStatus;
  suggested_action: CSVActionType;
  skip_reason?: string;
  raw_line: string;
  matched_transaction?: Transaction;
}

export interface CSVPreviewResponse {
  profile_id: string;
  profile_name: string;
  detected_encoding: string;
  detected_profile?: CSVProfile;
  used_llm_detect?: boolean;
  ai_categorized_count: number;
  ai_categorize_error?: string;
  summary: {
    total: number;
    new: number;
    reconciled: number;
    possible_duplicate: number;
    skipped: number;
  };
  rows: CSVPreviewRow[];
}

export interface ReportScheduleConfig {
  enabled: boolean;
  time: string;
  day_of_week: number;
  day_of_month: number;
  use_ai_summary: boolean;
  channel_ids: string[];
  last_sent_key?: string;
}

export interface ReportSettings {
  daily: ReportScheduleConfig;
  weekly: ReportScheduleConfig;
  monthly: ReportScheduleConfig;
  template?: string;
}

export interface RecurringRule {
  id: string;
  name: string;
  tx_type: TxType;
  amount: number;
  currency: string;
  merchant: string;
  category_id: string;
  payment_method: string;
  tags?: string[];
  note: string;
  frequency: 'daily' | 'weekly' | 'monthly';
  day_of_week: number;
  day_of_month: number;
  next_run_date: string;
  last_run_date?: string;
  enabled: boolean;
  created_at?: string;
}

export interface CSVDetectResult {
  profile: CSVProfile;
  detected_encoding: string;
  headers: string[];
  sample_rows: string[][];
  used_llm: boolean;
}

export interface ReportFilterOptions {
  from_date?: string;
  to_date?: string;
  tag?: string;
  payment_method?: string;
  exclude_categories?: string[];
}

export interface ReportData {
  period: 'daily' | 'weekly' | 'monthly' | 'custom';
  label: string;
  currency: string;
  total_amount: number;
  total_income?: number;
  total_refund?: number;
  prev_total_amount: number;
  delta_percent: number;
  transaction_count: number;
  daily_average?: number;
  projected_spend?: number;
  monthly_budget?: number;
  top_categories?: CategorySpend[];
  top_transactions?: Transaction[];
  payment_methods?: Array<{ payment_method: string; total_amount: number; count: number }>;
  top_tags?: Array<{ tag: string; total_amount: number; count: number }>;
  ai_summary?: string;
  title: string;
  message: string;
}

export interface QuickParseResult {
  tx_type?: TxType;
  amount: number;
  currency: string;
  merchant: string;
  branch?: string;
  category_id: string;
  payment_method: string;
  occurred_at: string;
  tags?: string[];
  confidence: number;
  reason: string;
  used_llm: boolean;
}

export interface TransactionSummary {
  count: number;
  net_spend: number;
  income_total: number;
  refund_total: number;
}

export interface RegionPreset {
  id: string;
  name: string;
  description: string;
  default_currency: string;
  timezone: string;
  payment_methods: string[];
  custom_instructions: string;
  sender_whitelist: string[];
  csv_profiles: CSVProfile[];
}

export interface AllSettings {
  general: GeneralSettings;
  llm: LLMSettings;
  dedup: DedupSettings;
  email: EmailSettings;
  reports: ReportSettings;
  security: SecuritySettings;
}

export interface CategorySpend {
  category_id: string;
  category_name: string;
  category_icon: string;
  category_color: string;
  budget_monthly: number;
  total_amount: number;
  count: number;
}

export interface DailySpend {
  date: string;
  total_amount: number;
  count: number;
}

export type DashboardPeriod = 'day' | 'week' | 'month' | 'year';

export interface DashboardSummary {
  period?: DashboardPeriod;
  label?: string;
  month: string;
  period_start?: string;
  period_end?: string;
  billing_cycle_start_day?: number;
  monthly_budget?: number;
  budget_alert_threshold?: number;
  currency: string;
  total_amount: number;
  total_income: number;
  total_refund: number;
  net_amount: number;
  transaction_count: number;
  needs_review_count: number;
  skipped_count: number;
  category_breakdown: CategorySpend[];
  daily_trend: DailySpend[];
  recent_transactions: Transaction[];
}
