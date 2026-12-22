import type { AllSettings, Category } from '../../types';

export type SettingsTab =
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

export interface SettingsTabProps {
  settings: AllSettings;
  categories: Category[];
  flash: (text: string) => void;
  onRefreshAll: () => void;
}

export const ALL_EVENTS = [
  { id: 'expense.recorded', zh: '記帳成功 (Recorded)', en: 'Expense Recorded', ja: '記帳完了 (Recorded)' },
  { id: 'event.reconciled', zh: '自動對數成功 (Reconciled)', en: 'Auto Reconciled', ja: '自動照合 (Reconciled)' },
  { id: 'event.skipped', zh: '略過通知 (Skipped)', en: 'Event Skipped', ja: 'スキップ通知 (Skipped)' },
  { id: 'event.duplicate', zh: '重覆攔截 (Duplicate)', en: 'Duplicate Blocked', ja: '重複ブロック (Duplicate)' },
  { id: 'event.needs_review', zh: '待人工確認 (Needs Review)', en: 'Needs Review', ja: '要確認 (Needs Review)' },
  { id: 'budget.alert', zh: '預算警戒 / 超支 (Budget Alert)', en: 'Budget Alert', ja: '予算アラート (Budget Alert)' },
  { id: 'csv.imported', zh: 'CSV 匯入完成 (CSV Imported)', en: 'CSV Imported', ja: 'CSV取込完了 (CSV Imported)' },
];
