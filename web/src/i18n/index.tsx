import React, { createContext, useContext, useEffect, useState } from 'react';

export type Locale = 'zh-TW' | 'en' | 'ja';

export const LOCALE_OPTIONS: Array<{ id: Locale; label: string }> = [
  { id: 'zh-TW', label: '繁體中文' },
  { id: 'en', label: 'English' },
  { id: 'ja', label: '日本語' },
];

const MESSAGES: Record<Locale, Record<string, string>> = {
  'zh-TW': {
    'nav.dashboard': '總覽',
    'nav.transactions': '交易紀錄',
    'nav.inbox': '事件匣',
    'nav.csv': 'CSV 匯入',
    'nav.settings': '系統設定',
    'action.quickAdd': '手動記數',
    'action.quickAddShort': '記數',
    'dashboard.title': '總覽 Dashboard',
    'dashboard.netSpend': '本月淨支出',
    'dashboard.period.day': '日',
    'dashboard.period.week': '週',
    'dashboard.period.month': '月',
    'dashboard.period.year': '年',
    'dashboard.today': '今天',
    'dashboard.spend.day': '當日淨支出',
    'dashboard.spend.week': '本週淨支出',
    'dashboard.spend.month': '本月淨支出',
    'dashboard.spend.year': '本年淨支出',
    'dashboard.trend.day': '每小時支出分佈',
    'dashboard.trend.week': '每日支出趨勢',
    'dashboard.trend.month': '每日支出趨勢',
    'dashboard.trend.year': '每月支出趨勢',
    'dashboard.dailyTrend': '每日支出趨勢',
    'dashboard.categoryBreakdown': '分類佔比',
    'dashboard.recentTx': '最近交易',
    'dashboard.seeAll': '睇全部 →',
    'dashboard.quickRecord': '快速記帳',
    'dashboard.manualEntry': '手動入數',
    'tx.title': '交易紀錄',
    'tx.exportCsv': '匯出 CSV',
    'tx.searchPlaceholder': '搜尋商戶 / 備註 / 付款方式 / 標籤...',
    'tx.tagPlaceholder': '標籤篩選 (e.g. travel)',
    'tx.allCategories': '全部分類',
    'tx.allSources': '全部來源',
    'tx.allTypes': '全部類型',
    'tx.type.expense': '支出',
    'tx.type.income': '收入',
    'tx.type.refund': '退款',
    'tx.type.transfer': '轉帳',
    'csv.title': 'CSV 匯入及對數',
    'csv.autoDetect': '自動偵測欄位',
    'settings.title': '系統設定 Settings',
    'settings.tab.general': '一般 & 分類',
    'settings.tab.automation': '固定 & 規則',
    'settings.tab.sources': '入帳來源',
    'settings.tab.llm': 'AI / LLM',
    'settings.tab.notify': '通知 & 報告',
    'settings.language': '介面語言 (Language)',
  },
  en: {
    'nav.dashboard': 'Dashboard',
    'nav.transactions': 'Transactions',
    'nav.inbox': 'Event Inbox',
    'nav.csv': 'CSV Import',
    'nav.settings': 'Settings',
    'action.quickAdd': 'Quick Add',
    'action.quickAddShort': 'Add',
    'dashboard.title': 'Dashboard',
    'dashboard.netSpend': 'Monthly Net Spend',
    'dashboard.period.day': 'Day',
    'dashboard.period.week': 'Week',
    'dashboard.period.month': 'Month',
    'dashboard.period.year': 'Year',
    'dashboard.today': 'Today',
    'dashboard.spend.day': 'Daily Net Spend',
    'dashboard.spend.week': 'Weekly Net Spend',
    'dashboard.spend.month': 'Monthly Net Spend',
    'dashboard.spend.year': 'Yearly Net Spend',
    'dashboard.trend.day': 'Hourly Spending',
    'dashboard.trend.week': 'Daily Spending Trend',
    'dashboard.trend.month': 'Daily Spending Trend',
    'dashboard.trend.year': 'Monthly Spending Trend',
    'dashboard.dailyTrend': 'Daily Spending Trend',
    'dashboard.categoryBreakdown': 'Category Breakdown',
    'dashboard.recentTx': 'Recent Transactions',
    'dashboard.seeAll': 'View all →',
    'dashboard.quickRecord': 'Quick Entry',
    'dashboard.manualEntry': 'Add Transaction',
    'tx.title': 'Transactions',
    'tx.exportCsv': 'Export CSV',
    'tx.searchPlaceholder': 'Search merchant / note / method / tag...',
    'tx.tagPlaceholder': 'Filter tag (e.g. travel)',
    'tx.allCategories': 'All Categories',
    'tx.allSources': 'All Sources',
    'tx.allTypes': 'All Types',
    'tx.type.expense': 'Expense',
    'tx.type.income': 'Income',
    'tx.type.refund': 'Refund',
    'tx.type.transfer': 'Transfer',
    'csv.title': 'CSV Import & Reconcile',
    'csv.autoDetect': 'Auto-Detect Columns',
    'settings.title': 'Settings',
    'settings.tab.general': 'General & Categories',
    'settings.tab.automation': 'Recurring & Rules',
    'settings.tab.sources': 'Ingest Sources',
    'settings.tab.llm': 'AI / LLM',
    'settings.tab.notify': 'Notify & Reports',
    'settings.language': 'Interface Language',
  },
  ja: {
    'nav.dashboard': 'ダッシュボード',
    'nav.transactions': '取引履歴',
    'nav.inbox': '受信ボックス',
    'nav.csv': 'CSV取込',
    'nav.settings': '設定',
    'action.quickAdd': '手動入力',
    'action.quickAddShort': '追加',
    'dashboard.title': 'ダッシュボード',
    'dashboard.netSpend': '今月の純支出',
    'dashboard.period.day': '日',
    'dashboard.period.week': '週',
    'dashboard.period.month': '月',
    'dashboard.period.year': '年',
    'dashboard.today': '今日',
    'dashboard.spend.day': '日別純支出',
    'dashboard.spend.week': '週別純支出',
    'dashboard.spend.month': '今月の純支出',
    'dashboard.spend.year': '年間純支出',
    'dashboard.trend.day': '時間帯別支出',
    'dashboard.trend.week': '日別支出推移',
    'dashboard.trend.month': '日別支出推移',
    'dashboard.trend.year': '月別支出推移',
    'dashboard.dailyTrend': '日別支出推移',
    'dashboard.categoryBreakdown': 'カテゴリ別内訳',
    'dashboard.recentTx': '最近の取引',
    'dashboard.seeAll': 'すべて見る →',
    'dashboard.quickRecord': 'クイック入力',
    'dashboard.manualEntry': '取引を追加',
    'tx.title': '取引履歴',
    'tx.exportCsv': 'CSV出力',
    'tx.searchPlaceholder': '店舗 / メモ / 支払方法 / タグを検索...',
    'tx.tagPlaceholder': 'タグ絞り込み (例: travel)',
    'tx.allCategories': '全カテゴリ',
    'tx.allSources': '全ソース',
    'tx.allTypes': '全タイプ',
    'tx.type.expense': '支出',
    'tx.type.income': '収入',
    'tx.type.refund': '返金',
    'tx.type.transfer': '振替',
    'csv.title': 'CSVインポート・照合',
    'csv.autoDetect': '列を自動検出',
    'settings.title': 'システム設定',
    'settings.tab.general': '一般・カテゴリ',
    'settings.tab.automation': '定期・ルール',
    'settings.tab.sources': '取込ソース',
    'settings.tab.llm': 'AI / LLM',
    'settings.tab.notify': '通知・レポート',
    'settings.language': '表示言語 (Language)',
  },
};

function detectInitialLocale(): Locale {
  try {
    const saved = localStorage.getItem('moneyeasy_lang') as Locale | null;
    if (saved && saved in MESSAGES) return saved;
    const nav = (navigator.language || '').toLowerCase();
    if (nav.startsWith('ja')) return 'ja';
    if (nav.startsWith('zh')) return 'zh-TW';
    if (nav.startsWith('en')) return 'en';
  } catch {
    // ignore storage errors
  }
  return 'zh-TW';
}

interface I18nContextValue {
  lang: Locale;
  setLang: (next: Locale) => void;
  t: (key: string) => string;
}

const I18nContext = createContext<I18nContextValue>({
  lang: 'zh-TW',
  setLang: () => {},
  t: (key) => MESSAGES['zh-TW'][key] || key,
});

export const I18nProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [lang, setLangState] = useState<Locale>(detectInitialLocale);

  useEffect(() => {
    try {
      localStorage.setItem('moneyeasy_lang', lang);
    } catch {
      // ignore
    }
  }, [lang]);

  const t = (key: string) => MESSAGES[lang]?.[key] || MESSAGES['zh-TW'][key] || key;

  return (
    <I18nContext.Provider value={{ lang, setLang: setLangState, t }}>
      {children}
    </I18nContext.Provider>
  );
};

export function useI18n() {
  return useContext(I18nContext);
}
