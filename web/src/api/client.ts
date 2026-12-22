import type {
  AllSettings,
  CSVPreviewResponse,
  CSVProfile,
  Category,
  DashboardSummary,
  DedupSettings,
  EmailSettings,
  GeneralSettings,
  IMAPAccount,
  LLMSettings,
  NotificationChannel,
  QuickParseResult,
  RawEvent,
  ReportData,
  ReportSettings,
  Rule,
  SecuritySettings,
  Transaction,
} from '../types';

const LEGACY_PASS_STORAGE_KEY = 'moneyeasy_app_password';

export function clearLegacySavedPassword() {
  try {
    localStorage.removeItem(LEGACY_PASS_STORAGE_KEY);
  } catch {
    // ignore storage errors
  }
}

let unauthorizedHandler: (() => void) | null = null;

export function setUnauthorizedHandler(fn: (() => void) | null) {
  unauthorizedHandler = fn;
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  if (!headers.has('Content-Type') && init.body && typeof init.body === 'string') {
    headers.set('Content-Type', 'application/json');
  }

  const res = await fetch(`/api/v1${path}`, { ...init, headers, credentials: 'same-origin' });
  if (!res.ok) {
    if (res.status === 401 && path !== '/auth/verify' && unauthorizedHandler) {
      unauthorizedHandler();
    }
    let msg = `HTTP ${res.status}`;
    try {
      const data = await res.json();
      if (data?.error) msg = data.error;
    } catch {
      // ignore non-json error body
    }
    throw new Error(msg);
  }
  return res.json() as Promise<T>;
}

export const api = {
  health: () =>
    request<{ status: string; version: string; commit?: string; build_date?: string }>('/health'),
  authStatus: () => request<{ password_required: boolean; authenticated: boolean }>('/auth/status'),
  authVerify: (password: string) =>
    request<{ ok: boolean }>('/auth/verify', { method: 'POST', body: JSON.stringify({ password }) }),
  authLogout: () => request<{ ok: boolean }>('/auth/logout', { method: 'POST' }),

  getDashboard: (period: 'day' | 'week' | 'month' | 'year' = 'month', date?: string) => {
    const qs = new URLSearchParams();
    qs.set('period', period);
    if (date) qs.set('date', date);
    return request<DashboardSummary>(`/dashboard?${qs.toString()}`);
  },

  listTransactions: (params: {
    month?: string;
    from_date?: string;
    to_date?: string;
    category_id?: string;
    payment_method?: string;
    reconciled?: string;
    source?: string;
    tx_type?: string;
    tag?: string;
    q?: string;
    sort?: string;
    limit?: number;
    offset?: number;
  } = {}) => {
    const qs = new URLSearchParams();
    if (params.month) qs.set('month', params.month);
    if (params.from_date) qs.set('from_date', params.from_date);
    if (params.to_date) qs.set('to_date', params.to_date);
    if (params.category_id) qs.set('category_id', params.category_id);
    if (params.payment_method) qs.set('payment_method', params.payment_method);
    if (params.reconciled) qs.set('reconciled', params.reconciled);
    if (params.source) qs.set('source', params.source);
    if (params.tx_type) qs.set('tx_type', params.tx_type);
    if (params.tag) qs.set('tag', params.tag);
    if (params.q) qs.set('q', params.q);
    if (params.sort) qs.set('sort', params.sort);
    if (params.limit) qs.set('limit', String(params.limit));
    if (params.offset) qs.set('offset', String(params.offset));
    const query = qs.toString();
    return request<Transaction[]>(`/transactions${query ? `?${query}` : ''}`);
  },
  getTransactionsSummary: (params: {
    month?: string;
    from_date?: string;
    to_date?: string;
    category_id?: string;
    payment_method?: string;
    reconciled?: string;
    source?: string;
    tx_type?: string;
    tag?: string;
    q?: string;
  } = {}) => {
    const qs = new URLSearchParams();
    if (params.month) qs.set('month', params.month);
    if (params.from_date) qs.set('from_date', params.from_date);
    if (params.to_date) qs.set('to_date', params.to_date);
    if (params.category_id) qs.set('category_id', params.category_id);
    if (params.payment_method) qs.set('payment_method', params.payment_method);
    if (params.reconciled) qs.set('reconciled', params.reconciled);
    if (params.source) qs.set('source', params.source);
    if (params.tx_type) qs.set('tx_type', params.tx_type);
    if (params.tag) qs.set('tag', params.tag);
    if (params.q) qs.set('q', params.q);
    const query = qs.toString();
    return request<import('../types').TransactionSummary>(`/transactions/summary${query ? `?${query}` : ''}`);
  },
  createTransaction: (data: {
    tx_type?: string;
    amount: number;
    currency: string;
    merchant: string;
    branch?: string;
    category_id: string;
    payment_method: string;
    occurred_at: string;
    tags?: string[];
    note: string;
  }) => request<Transaction>('/transactions', { method: 'POST', body: JSON.stringify(data) }),
  updateTransaction: (
    id: string,
    data: {
      tx_type?: string;
      amount: number;
      currency: string;
      merchant: string;
      branch?: string;
      category_id: string;
      payment_method: string;
      occurred_at: string;
      is_reconciled: boolean;
      tags?: string[];
      note: string;
    },
  ) => request<Transaction>(`/transactions/${id}`, { method: 'PUT', body: JSON.stringify(data) }),
  deleteTransaction: (id: string) => request<{ deleted: boolean }>(`/transactions/${id}`, { method: 'DELETE' }),
  bulkTransactions: (payload: {
    ids: string[];
    action: 'delete' | 'set_category' | 'add_tag';
    category_id?: string;
    tag?: string;
  }) =>
    request<{ affected: number }>('/transactions/bulk', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  listEvents: (params: { status?: string; source?: string; q?: string } = {}) => {
    const qs = new URLSearchParams();
    if (params.status) qs.set('status', params.status);
    if (params.source) qs.set('source', params.source);
    if (params.q) qs.set('q', params.q);
    const query = qs.toString();
    return request<RawEvent[]>(`/events${query ? `?${query}` : ''}`);
  },
  forceRecordEvent: (
    id: string,
    data: {
      tx_type?: string;
      amount: number;
      currency: string;
      merchant: string;
      branch?: string;
      category_id: string;
      payment_method: string;
      occurred_at: string;
      tags?: string[];
      note: string;
    },
  ) => request<{ event: RawEvent; transaction?: Transaction }>(`/events/${id}/record`, { method: 'POST', body: JSON.stringify(data) }),
  retryEvent: (id: string) =>
    request<{ event: RawEvent; transaction?: Transaction }>(`/events/${id}/retry`, { method: 'POST' }),
  retryPendingEvents: () =>
    request<{
      total: number;
      recorded: number;
      reconciled: number;
      skipped: number;
      duplicate: number;
      needs_review: number;
    }>('/events/retry-pending', { method: 'POST' }),
  dismissEvent: (id: string) =>
    request<RawEvent>(`/events/${id}/dismiss`, { method: 'POST' }),
  clearEvents: (statuses: string[]) =>
    request<{ deleted_count: number }>('/events/clear', {
      method: 'POST',
      body: JSON.stringify({ statuses }),
    }),
  deleteEvent: (id: string) => request<{ deleted: boolean }>(`/events/${id}`, { method: 'DELETE' }),

  simulatePush: (apiKey: string, payload: { app: string; title: string; body: string; text?: string }) =>
    request<{ event: RawEvent; transaction?: Transaction }>('/ingest/push', {
      method: 'POST',
      headers: { 'X-API-Key': apiKey },
      body: JSON.stringify(payload),
    }),
  simulateEmail: (apiKey: string, payload: { from: string; subject: string; body: string; message_id?: string }) =>
    request<{ event: RawEvent; transaction?: Transaction }>('/ingest/email', {
      method: 'POST',
      headers: { 'X-API-Key': apiKey },
      body: JSON.stringify(payload),
    }),
  syncEmailNow: (accountId?: string, sinceDays?: number) =>
    request<{ processed: number }>('/ingest/email/sync', {
      method: 'POST',
      body: JSON.stringify({
        ...(accountId ? { account_id: accountId } : {}),
        ...(sinceDays && sinceDays > 0 ? { since_days: sinceDays } : {}),
      }),
    }),
  testEmailIMAP: (cfg: Partial<IMAPAccount> | EmailSettings) =>
    request<{ ok: boolean; folders?: string[] }>('/ingest/email/test', {
      method: 'POST',
      body: JSON.stringify(cfg),
    }),

  listCSVProfiles: () => request<CSVProfile[]>('/csv/profiles'),
  createCSVProfile: (data: Partial<CSVProfile>) =>
    request<CSVProfile>('/csv/profiles', { method: 'POST', body: JSON.stringify(data) }),
  updateCSVProfile: (id: string, data: Partial<CSVProfile>) =>
    request<CSVProfile>(`/csv/profiles/${id}`, { method: 'PUT', body: JSON.stringify(data) }),
  deleteCSVProfile: (id: string) => request<{ deleted: boolean }>(`/csv/profiles/${id}`, { method: 'DELETE' }),

  previewCSVFile: async (profileId: string, file: File, useAI = true): Promise<CSVPreviewResponse> => {
    const fd = new FormData();
    fd.append('profile_id', profileId);
    fd.append('use_ai', useAI ? 'true' : 'false');
    fd.append('file', file);
    const res = await fetch('/api/v1/csv/preview', { method: 'POST', body: fd, credentials: 'same-origin' });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new Error(data?.error || `HTTP ${res.status}`);
    }
    return res.json();
  },
  previewCSVText: (profileId: string, csvText: string, useAI = true) =>
    request<CSVPreviewResponse>('/csv/preview', {
      method: 'POST',
      body: JSON.stringify({ profile_id: profileId, csv_text: csvText, use_ai: useAI }),
    }),
  commitCSV: (payload: {
    profile_id: string;
    rows: Array<{
      row_number: number;
      action: string;
      occurred_at: string;
      merchant: string;
      branch?: string;
      tx_type?: string;
      amount: number;
      currency: string;
      payment_method: string;
      category_id: string;
      tags?: string[];
      matched_transaction_id?: string;
      raw_line: string;
    }>;
  }) =>
    request<{ imported_count: number; reconciled_count: number; skipped_count: number }>('/csv/commit', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  downloadTransactionsCSV: async (params: {
    month?: string;
    from_date?: string;
    to_date?: string;
    category_id?: string;
    payment_method?: string;
    reconciled?: string;
    source?: string;
    tx_type?: string;
    tag?: string;
    q?: string;
    sort?: string;
  } = {}) => {
    const qs = new URLSearchParams();
    if (params.month) qs.set('month', params.month);
    if (params.from_date) qs.set('from_date', params.from_date);
    if (params.to_date) qs.set('to_date', params.to_date);
    if (params.category_id) qs.set('category_id', params.category_id);
    if (params.payment_method) qs.set('payment_method', params.payment_method);
    if (params.reconciled) qs.set('reconciled', params.reconciled);
    if (params.source) qs.set('source', params.source);
    if (params.tx_type) qs.set('tx_type', params.tx_type);
    if (params.tag) qs.set('tag', params.tag);
    if (params.q) qs.set('q', params.q);
    if (params.sort) qs.set('sort', params.sort);
    const q = qs.toString();
    const res = await fetch(`/api/v1/transactions/export${q ? `?${q}` : ''}`, { credentials: 'same-origin' });
    if (!res.ok) {
      throw new Error(`匯出失敗 (HTTP ${res.status})`);
    }
    const blob = await res.blob();
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `moneyeasy-transactions-${new Date().toISOString().slice(0, 10)}.csv`;
    a.click();
    URL.revokeObjectURL(url);
  },

  testRules: (payload: { scope: string; app_name: string; merchant: string; text: string }) =>
    request<{
      prefilter_skipped: boolean;
      skip_reason: string;
      matched_categorize: boolean;
      category_id: string;
      category_name: string;
      payment_method: string;
    }>('/rules/test', { method: 'POST', body: JSON.stringify(payload) }),

  testLLM: (cfg: LLMSettings, sampleText?: string, target?: 'primary' | 'fallback') =>
    request<{ ok: boolean; provider: string; latency_ms: number; result: unknown }>('/settings/llm/test', {
      method: 'POST',
      body: JSON.stringify({ ...cfg, sample_text: sampleText, target }),
    }),

  listLLMModels: (cfg: { provider: string; api_key?: string; base_url?: string; slot?: 'primary' | 'fallback' }) =>
    request<{ provider: string; models: string[] }>('/settings/llm/models', {
      method: 'POST',
      body: JSON.stringify(cfg),
    }),

  getLLMDefaults: () =>
    request<{
      extraction_system_prompt: string;
      report_system_prompt: string;
      csv_categorize_system_prompt: string;
      csv_detect_system_prompt: string;
    }>('/settings/llm/defaults'),

  listCategories: () => request<Category[]>('/categories'),
  createCategory: (data: Partial<Category>) =>
    request<Category>('/categories', { method: 'POST', body: JSON.stringify(data) }),
  updateCategory: (id: string, data: Partial<Category>) =>
    request<Category>(`/categories/${id}`, { method: 'PUT', body: JSON.stringify(data) }),
  deleteCategory: (id: string) => request<{ deleted: boolean }>(`/categories/${id}`, { method: 'DELETE' }),

  listRules: () => request<Rule[]>('/rules'),
  createRule: (data: Partial<Rule>) => request<Rule>('/rules', { method: 'POST', body: JSON.stringify(data) }),
  updateRule: (id: string, data: Partial<Rule>) =>
    request<Rule>(`/rules/${id}`, { method: 'PUT', body: JSON.stringify(data) }),
  deleteRule: (id: string) => request<{ deleted: boolean }>(`/rules/${id}`, { method: 'DELETE' }),

  listChannelTypes: () => request<import('../types').NotificationTargetMeta[]>('/channels/types'),
  listChannels: () => request<NotificationChannel[]>('/channels'),
  createChannel: (data: Partial<NotificationChannel>) =>
    request<NotificationChannel>('/channels', { method: 'POST', body: JSON.stringify(data) }),
  updateChannel: (id: string, data: Partial<NotificationChannel>) =>
    request<NotificationChannel>(`/channels/${id}`, { method: 'PUT', body: JSON.stringify(data) }),
  deleteChannel: (id: string) => request<{ deleted: boolean }>(`/channels/${id}`, { method: 'DELETE' }),
  testChannel: (id: string) => request<{ sent: boolean }>(`/channels/${id}/test`, { method: 'POST' }),

  getSettings: () => request<AllSettings>('/settings'),
  updateGeneralSettings: (data: GeneralSettings) =>
    request<GeneralSettings>('/settings/general', { method: 'PUT', body: JSON.stringify(data) }),
  updateLLMSettings: (data: LLMSettings) =>
    request<LLMSettings>('/settings/llm', { method: 'PUT', body: JSON.stringify(data) }),
  updateDedupSettings: (data: DedupSettings) =>
    request<DedupSettings>('/settings/dedup', { method: 'PUT', body: JSON.stringify(data) }),
  updateEmailSettings: (data: EmailSettings) =>
    request<EmailSettings>('/settings/email', { method: 'PUT', body: JSON.stringify(data) }),
  updateReportSettings: (data: ReportSettings) =>
    request<ReportSettings>('/settings/reports', { method: 'PUT', body: JSON.stringify(data) }),
  rotateAPIKey: () => request<SecuritySettings>('/settings/security/rotate-key', { method: 'POST' }),

  parseQuickText: (text: string) =>
    request<QuickParseResult>('/parse/text', { method: 'POST', body: JSON.stringify({ text }) }),
  previewReport: (
    period: 'daily' | 'weekly' | 'monthly' | 'custom',
    use_ai: boolean,
    filters?: import('../types').ReportFilterOptions,
  ) =>
    request<ReportData>('/reports/preview', {
      method: 'POST',
      body: JSON.stringify({ period, use_ai, ...filters }),
    }),
  sendReportNow: (
    period: 'daily' | 'weekly' | 'monthly' | 'custom',
    channel_ids: string[],
    use_ai: boolean,
    filters?: import('../types').ReportFilterOptions,
  ) =>
    request<ReportData>('/reports/send', {
      method: 'POST',
      body: JSON.stringify({ period, channel_ids, use_ai, ...filters }),
    }),

  exportConfig: (includeSecrets = false) =>
    request<unknown>(`/config/export${includeSecrets ? '?include_secrets=true' : ''}`),
  importConfig: (data: unknown) =>
    request<{ imported: boolean }>('/config/import', { method: 'POST', body: JSON.stringify(data) }),
  downloadDatabaseBackup: async (): Promise<void> => {
    const res = await fetch('/api/v1/backup/database', { credentials: 'same-origin' });
    if (res.status === 401) {
      unauthorizedHandler?.();
      throw new Error('Unauthorized');
    }
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new Error(data?.error || `HTTP ${res.status}`);
    }
    const blob = await res.blob();
    const cd = res.headers.get('Content-Disposition') || '';
    const match = cd.match(/filename="([^"]+)"/);
    const filename = match?.[1] || `moneyeasy-backup-${new Date().toISOString().slice(0, 10)}.db`;
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = filename;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
  },
  listLLMProviders: () => request<import('../types').LLMProviderMeta[]>('/settings/llm/providers'),
  getDefaultReportTemplate: () => request<{ template: string }>('/reports/template/default'),
  detectCSVFile: async (file: File): Promise<import('../types').CSVDetectResult> => {
    const fd = new FormData();
    fd.append('file', file);
    const res = await fetch('/api/v1/csv/detect', { method: 'POST', body: fd, credentials: 'same-origin' });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new Error(data?.error || `HTTP ${res.status}`);
    }
    return res.json();
  },
  detectCSVText: (csvText: string) =>
    request<import('../types').CSVDetectResult>('/csv/detect', {
      method: 'POST',
      body: JSON.stringify({ csv_text: csvText }),
    }),
  listRecurring: () => request<import('../types').RecurringRule[]>('/recurring'),
  createRecurring: (data: Partial<import('../types').RecurringRule>) =>
    request<import('../types').RecurringRule>('/recurring', { method: 'POST', body: JSON.stringify(data) }),
  updateRecurring: (id: string, data: Partial<import('../types').RecurringRule>) =>
    request<import('../types').RecurringRule>(`/recurring/${id}`, { method: 'PUT', body: JSON.stringify(data) }),
  deleteRecurring: (id: string) => request<{ deleted: boolean }>(`/recurring/${id}`, { method: 'DELETE' }),
  runRecurringNow: () => request<{ created_count: number }>('/recurring/run', { method: 'POST' }),

  listRegionPresets: () => request<import('../types').RegionPreset[]>('/presets/regions'),
  applyRegionPreset: (preset_id: string, include_csv_profiles = true) =>
    request<AllSettings>('/presets/regions/apply', {
      method: 'POST',
      body: JSON.stringify({ preset_id, include_csv_profiles }),
    }),
};
