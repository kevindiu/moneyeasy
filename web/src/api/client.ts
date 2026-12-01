import type {
  AllSettings,
  CSVPreviewResponse,
  CSVProfile,
  Category,
  DashboardSummary,
  DedupSettings,
  EmailSettings,
  GeneralSettings,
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

const PASS_STORAGE_KEY = 'moneyeasy_app_password';

export function getSavedPassword(): string {
  return localStorage.getItem(PASS_STORAGE_KEY) || '';
}

export function setSavedPassword(pw: string) {
  if (pw) {
    localStorage.setItem(PASS_STORAGE_KEY, pw);
  } else {
    localStorage.removeItem(PASS_STORAGE_KEY);
  }
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  if (!headers.has('Content-Type') && init.body && typeof init.body === 'string') {
    headers.set('Content-Type', 'application/json');
  }
  const pw = getSavedPassword();
  if (pw && !headers.has('X-App-Password')) {
    headers.set('X-App-Password', pw);
  }

  const res = await fetch(`/api/v1${path}`, { ...init, headers });
  if (!res.ok) {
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

  getDashboard: (month?: string) =>
    request<DashboardSummary>(`/dashboard${month ? `?month=${encodeURIComponent(month)}` : ''}`),

  listTransactions: (params: { month?: string; category_id?: string; source?: string; q?: string } = {}) => {
    const qs = new URLSearchParams();
    if (params.month) qs.set('month', params.month);
    if (params.category_id) qs.set('category_id', params.category_id);
    if (params.source) qs.set('source', params.source);
    if (params.q) qs.set('q', params.q);
    const query = qs.toString();
    return request<Transaction[]>(`/transactions${query ? `?${query}` : ''}`);
  },
  createTransaction: (data: {
    amount: number;
    currency: string;
    merchant: string;
    category_id: string;
    payment_method: string;
    occurred_at: string;
    note: string;
  }) => request<Transaction>('/transactions', { method: 'POST', body: JSON.stringify(data) }),
  updateTransaction: (
    id: string,
    data: {
      amount: number;
      currency: string;
      merchant: string;
      category_id: string;
      payment_method: string;
      occurred_at: string;
      is_reconciled: boolean;
      note: string;
    },
  ) => request<Transaction>(`/transactions/${id}`, { method: 'PUT', body: JSON.stringify(data) }),
  deleteTransaction: (id: string) => request<{ deleted: boolean }>(`/transactions/${id}`, { method: 'DELETE' }),

  listEvents: (params: { status?: string; source?: string } = {}) => {
    const qs = new URLSearchParams();
    if (params.status) qs.set('status', params.status);
    if (params.source) qs.set('source', params.source);
    const query = qs.toString();
    return request<RawEvent[]>(`/events${query ? `?${query}` : ''}`);
  },
  forceRecordEvent: (
    id: string,
    data: {
      amount: number;
      currency: string;
      merchant: string;
      category_id: string;
      payment_method: string;
      occurred_at: string;
      note: string;
    },
  ) => request<{ event: RawEvent; transaction?: Transaction }>(`/events/${id}/record`, { method: 'POST', body: JSON.stringify(data) }),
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
  syncEmailNow: () => request<{ processed: number }>('/ingest/email/sync', { method: 'POST' }),
  testEmailIMAP: (cfg: EmailSettings) =>
    request<{ ok: boolean }>('/ingest/email/test', { method: 'POST', body: JSON.stringify(cfg) }),

  listCSVProfiles: () => request<CSVProfile[]>('/csv/profiles'),
  createCSVProfile: (data: Partial<CSVProfile>) =>
    request<CSVProfile>('/csv/profiles', { method: 'POST', body: JSON.stringify(data) }),
  updateCSVProfile: (id: string, data: Partial<CSVProfile>) =>
    request<CSVProfile>(`/csv/profiles/${id}`, { method: 'PUT', body: JSON.stringify(data) }),
  deleteCSVProfile: (id: string) => request<{ deleted: boolean }>(`/csv/profiles/${id}`, { method: 'DELETE' }),

  previewCSVFile: async (profileId: string, file: File): Promise<CSVPreviewResponse> => {
    const fd = new FormData();
    fd.append('profile_id', profileId);
    fd.append('file', file);
    const headers = new Headers();
    const pw = getSavedPassword();
    if (pw) headers.set('X-App-Password', pw);
    const res = await fetch('/api/v1/csv/preview', { method: 'POST', headers, body: fd });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new Error(data?.error || `HTTP ${res.status}`);
    }
    return res.json();
  },
  previewCSVText: (profileId: string, csvText: string) =>
    request<CSVPreviewResponse>('/csv/preview', {
      method: 'POST',
      body: JSON.stringify({ profile_id: profileId, csv_text: csvText }),
    }),
  commitCSV: (payload: {
    profile_id: string;
    rows: Array<{
      row_number: number;
      action: string;
      occurred_at: string;
      merchant: string;
      amount: number;
      currency: string;
      payment_method: string;
      category_id: string;
      matched_transaction_id?: string;
      raw_line: string;
    }>;
  }) =>
    request<{ imported_count: number; reconciled_count: number; skipped_count: number }>('/csv/commit', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  exportTransactionsCSVUrl: (params: { month?: string; category_id?: string; source?: string; q?: string } = {}) => {
    const qs = new URLSearchParams();
    if (params.month) qs.set('month', params.month);
    if (params.category_id) qs.set('category_id', params.category_id);
    if (params.source) qs.set('source', params.source);
    if (params.q) qs.set('q', params.q);
    const q = qs.toString();
    return `/api/v1/transactions/export${q ? `?${q}` : ''}`;
  },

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
  previewReport: (period: 'daily' | 'weekly' | 'monthly', use_ai: boolean) =>
    request<ReportData>('/reports/preview', { method: 'POST', body: JSON.stringify({ period, use_ai }) }),
  sendReportNow: (period: 'daily' | 'weekly' | 'monthly', channel_ids: string[], use_ai: boolean) =>
    request<ReportData>('/reports/send', {
      method: 'POST',
      body: JSON.stringify({ period, channel_ids, use_ai }),
    }),

  exportConfig: () => request<unknown>('/config/export'),
  importConfig: (data: unknown) =>
    request<{ imported: boolean }>('/config/import', { method: 'POST', body: JSON.stringify(data) }),
};
