import React, { Suspense, lazy, useCallback, useEffect, useState } from 'react';
import {
  Inbox,
  LayoutDashboard,
  ListOrdered,
  Lock,
  LogOut,
  Monitor,
  Moon,
  Plus,
  Settings,
  Sun,
  Wallet,
} from 'lucide-react';
import { api, clearLegacySavedPassword, setUnauthorizedHandler } from './api/client';
import { QuickAddModal, type QuickAddInitialData, txToInitial } from './components/QuickAddModal';
import { LOCALE_OPTIONS, type Locale, useI18n } from './i18n';
import { DashboardPage } from './pages/DashboardPage';
import { TransactionsPage } from './pages/TransactionsPage';
import type { AllSettings, Category, RawEvent, RawEventStatus, Transaction, TxType } from './types';

const CSVImportPage = lazy(() =>
  import('./pages/CSVImportPage').then((m) => ({ default: m.CSVImportPage })),
);
const InboxPage = lazy(() =>
  import('./pages/InboxPage').then((m) => ({ default: m.InboxPage })),
);
const SettingsPage = lazy(() =>
  import('./pages/SettingsPage').then((m) => ({ default: m.SettingsPage })),
);

type Tab = 'dashboard' | 'transactions' | 'inbox' | 'csv' | 'settings';
type ThemeMode = 'dark' | 'light' | 'system';

const VALID_TABS = new Set<Tab>(['dashboard', 'transactions', 'inbox', 'csv', 'settings']);

function parseHash(): { tab: Tab; settingsSubTab?: string } {
  const raw = window.location.hash.replace(/^#\/?/, '').trim();
  if (!raw) return { tab: 'dashboard' };
  const [head, sub] = raw.split('/');
  if (VALID_TABS.has(head as Tab)) {
    return { tab: head as Tab, settingsSubTab: head === 'settings' ? sub : undefined };
  }
  return { tab: 'dashboard' };
}

export function App() {
  const { lang, setLang, t, tr } = useI18n();
  const initialRoute = parseHash();
  const [tab, setTabState] = useState<Tab>(initialRoute.tab);
  const [settingsSubTab, setSettingsSubTab] = useState<string | undefined>(initialRoute.settingsSubTab);
  const [refreshKey, setRefreshKey] = useState(0);

  const [theme, setTheme] = useState<ThemeMode>(() => {
    const saved = localStorage.getItem('moneyeasy_theme');
    return saved === 'light' || saved === 'dark' || saved === 'system' ? saved : 'dark';
  });

  const [authChecked, setAuthChecked] = useState(false);
  const [passwordRequired, setPasswordRequired] = useState(false);
  const [needsLogin, setNeedsLogin] = useState(false);
  const [passwordInput, setPasswordInput] = useState('');
  const [loginError, setLoginError] = useState('');

  const [categories, setCategories] = useState<Category[]>([]);
  const [settings, setSettings] = useState<AllSettings | null>(null);
  const [appVersion, setAppVersion] = useState<string>('');
  const [needsReviewCount, setNeedsReviewCount] = useState(0);
  const [inboxInitialStatus, setInboxInitialStatus] = useState<'' | RawEventStatus>('');
  const [txInitialCategoryId, setTxInitialCategoryId] = useState('');
  const [txInitialMonth, setTxInitialMonth] = useState('');
  const [txInitialFromDate, setTxInitialFromDate] = useState('');
  const [txInitialToDate, setTxInitialToDate] = useState('');

  const setTab = useCallback((next: Tab, sub?: string) => {
    setTabState(next);
    if (next === 'settings') {
      if (sub) setSettingsSubTab(sub);
      const hash = sub ? `#settings/${sub}` : `#settings`;
      if (window.location.hash !== hash) window.location.hash = hash;
    } else {
      const hash = `#${next}`;
      if (window.location.hash !== hash) window.location.hash = hash;
    }
  }, []);

  useEffect(() => {
    const onHashChange = () => {
      const parsed = parseHash();
      setTabState(parsed.tab);
      if (parsed.settingsSubTab) setSettingsSubTab(parsed.settingsSubTab);
    };
    window.addEventListener('hashchange', onHashChange);
    return () => window.removeEventListener('hashchange', onHashChange);
  }, []);

  useEffect(() => {
    localStorage.setItem('moneyeasy_theme', theme);
    const apply = () => {
      const isLight =
        theme === 'light' ||
        (theme === 'system' && window.matchMedia('(prefers-color-scheme: light)').matches);
      document.documentElement.setAttribute('data-theme', isLight ? 'light' : 'dark');
    };
    apply();
    if (theme === 'system') {
      const mq = window.matchMedia('(prefers-color-scheme: light)');
      mq.addEventListener('change', apply);
      return () => mq.removeEventListener('change', apply);
    }
  }, [theme]);

  const cycleTheme = () => {
    setTheme((cur) => (cur === 'dark' ? 'light' : cur === 'light' ? 'system' : 'dark'));
  };

  const handleLogout = async () => {
    await api.authLogout().catch(() => {});
    clearLegacySavedPassword();
    setPasswordInput('');
    setNeedsLogin(true);
  };

  // Modal state
  const [modalOpen, setModalOpen] = useState(false);
  const [modalMode, setModalMode] = useState<'create' | 'edit' | 'rescue'>('create');
  const [modalInitial, setModalInitial] = useState<QuickAddInitialData | undefined>();
  const [rescueEventId, setRescueEventId] = useState<string | null>(null);

  const loadBootstrap = useCallback(async () => {
    const [cats, sett, reviewEvs] = await Promise.all([
      api.listCategories(),
      api.getSettings(),
      api.listEvents({ status: 'needs_review' }).catch(() => []),
    ]);
    setCategories(cats);
    setSettings(sett);
    setNeedsReviewCount(reviewEvs.length);
  }, []);

  useEffect(() => {
    setUnauthorizedHandler(() => {
      clearLegacySavedPassword();
      setNeedsLogin(true);
    });
    return () => setUnauthorizedHandler(null);
  }, []);

  useEffect(() => {
    api
      .health()
      .then((h) => {
        if (h?.version) setAppVersion(h.version);
      })
      .catch(() => {});
    api
      .authStatus()
      .then(async (st) => {
        setPasswordRequired(st.password_required);
        if (st.password_required && !st.authenticated) {
          setNeedsLogin(true);
        } else {
          setNeedsLogin(false);
          await loadBootstrap();
        }
      })
      .finally(() => setAuthChecked(true));
  }, [loadBootstrap]);

  const refreshAll = useCallback(() => {
    loadBootstrap();
    setRefreshKey((k) => k + 1);
  }, [loadBootstrap]);

  const handleLogin = async (e: React.FormEvent) => {
    e.preventDefault();
    setLoginError('');
    try {
      await api.authVerify(passwordInput);
      clearLegacySavedPassword();
      setPasswordInput('');
      setNeedsLogin(false);
      await loadBootstrap();
    } catch {
      setLoginError(tr('密碼唔正確', 'Incorrect password', 'パスワードが正しくありません'));
    }
  };

  const openQuickAdd = () => {
    setModalMode('create');
    setModalInitial(undefined);
    setRescueEventId(null);
    setModalOpen(true);
  };

  const openEditTx = (tx: Transaction) => {
    setModalMode('edit');
    setModalInitial(txToInitial(tx));
    setRescueEventId(null);
    setModalOpen(true);
  };

  const openRescueEvent = (ev: RawEvent, prefill: QuickAddInitialData) => {
    setModalMode('rescue');
    setModalInitial(prefill);
    setRescueEventId(ev.id);
    setModalOpen(true);
  };

  const handleModalSubmit = async (data: {
    tx_type: TxType;
    amount: number;
    currency: string;
    merchant: string;
    branch: string;
    category_id: string;
    payment_method: string;
    occurred_at: string;
    is_reconciled: boolean;
    tags: string[];
    note: string;
    create_rule?: boolean;
  }) => {
    if (modalMode === 'edit' && modalInitial?.id) {
      await api.updateTransaction(modalInitial.id, data);
    } else if (modalMode === 'rescue' && rescueEventId) {
      await api.forceRecordEvent(rescueEventId, data);
    } else {
      await api.createTransaction(data);
    }
    if (data.create_rule && data.merchant.trim() && data.category_id) {
      await api.createRule({
        name: `${tr('商戶規則', 'Merchant rule', '店舗ルール')}: ${data.merchant.trim()}`,
        scope: 'all',
        rule_type: 'categorize',
        pattern: data.merchant.trim(),
        match_type: 'contains',
        priority: 30,
        enabled: true,
        action: {
          category_id: data.category_id,
          payment_method: data.payment_method || undefined,
        },
      });
    }
    refreshAll();
  };

  const handleModalDelete = async (id: string) => {
    await api.deleteTransaction(id);
    refreshAll();
  };

  if (!authChecked) {
    return (
      <div className="min-h-screen flex items-center justify-center bg-slate-950 text-slate-400 text-sm">
        {tr('載入中...', 'Loading...', '読み込み中...')}
      </div>
    );
  }

  if (needsLogin) {
    return (
      <div className="min-h-screen flex items-center justify-center bg-slate-950 p-4">
        <form
          onSubmit={handleLogin}
          className="w-full max-w-sm p-6 rounded-2xl bg-slate-900 border border-slate-800 space-y-4"
        >
          <div className="flex items-center gap-2 text-white font-bold text-lg">
            <Lock className="w-5 h-5 text-emerald-400" />
            {tr('MoneyEasy 登入', 'MoneyEasy Sign In', 'MoneyEasy ログイン')}
          </div>
          {loginError && <div className="text-xs text-red-400">{loginError}</div>}
          <input
            type="password"
            placeholder={tr('輸入 APP_PASSWORD', 'Enter APP_PASSWORD', 'APP_PASSWORD を入力')}
            value={passwordInput}
            onChange={(e) => setPasswordInput(e.target.value)}
            className="w-full px-3.5 py-2.5 rounded-xl bg-slate-950 border border-slate-700 text-white"
          />
          <button
            type="submit"
            className="w-full py-2.5 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-sm"
          >
            {tr('進入', 'Sign In', 'ログイン')}
          </button>
        </form>
      </div>
    );
  }

  const navItems: { id: Tab; label: string; icon: React.ComponentType<{ className?: string }> }[] = [
    { id: 'dashboard', label: t('nav.dashboard'), icon: LayoutDashboard },
    { id: 'transactions', label: t('nav.transactions'), icon: ListOrdered },
    { id: 'inbox', label: t('nav.inbox'), icon: Inbox },
    { id: 'settings', label: t('nav.settings'), icon: Settings },
  ];

  const isNavActive = (id: Tab) => tab === id || (id === 'transactions' && tab === 'csv');

  return (
    <div className="min-h-screen bg-slate-950 text-slate-100 flex flex-col md:flex-row">
      {/* Desktop Sidebar */}
      <aside className="hidden md:flex md:w-60 md:flex-col md:fixed md:inset-y-0 bg-slate-900/70 border-r border-slate-800 p-4">
        <div className="flex items-center gap-2.5 px-2 py-2 mb-6">
          <div className="w-9 h-9 rounded-xl bg-emerald-500/20 border border-emerald-500/40 flex items-center justify-center">
            <Wallet className="w-5 h-5 text-emerald-400" />
          </div>
          <div>
            <div className="font-bold text-white leading-tight">MoneyEasy</div>
            <div className="text-[11px] text-slate-400">
              {tr('自動化個人記數', 'Personal Finance Tracker', '自動家計簿')}{appVersion ? ` · ${appVersion}` : ''}
            </div>
          </div>
        </div>

        <nav className="space-y-1 flex-1">
          {navItems.map((item) => {
            const Icon = item.icon;
            const active = isNavActive(item.id);
            return (
              <button
                key={item.id}
                onClick={() => setTab(item.id)}
                className={`w-full flex items-center justify-between px-3.5 py-2.5 rounded-xl text-sm font-medium transition ${
                  active
                    ? 'bg-emerald-500/15 text-emerald-300 border border-emerald-500/30'
                    : 'text-slate-400 hover:text-white hover:bg-slate-800/60'
                }`}
              >
                <span className="flex items-center gap-3">
                  <Icon className="w-4 h-4" />
                  {item.label}
                </span>
                {item.id === 'inbox' && needsReviewCount > 0 && (
                  <span className="px-1.5 py-0.5 rounded-full bg-amber-500 text-slate-950 text-[10px] font-bold leading-none">
                    {needsReviewCount > 99 ? '99+' : needsReviewCount}
                  </span>
                )}
              </button>
            );
          })}
        </nav>

        <div className="mt-4 space-y-2">
          <button
            onClick={openQuickAdd}
            className="w-full flex items-center justify-center gap-2 py-3 rounded-xl bg-emerald-500 hover:bg-emerald-400 text-slate-950 font-semibold text-sm shadow-lg shadow-emerald-500/20 transition"
          >
            <Plus className="w-4 h-4" /> {t('action.quickAdd')}
          </button>
          <div className="flex items-center gap-1.5">
            <select
              aria-label="Language"
              value={lang}
              onChange={(e) => setLang(e.target.value as Locale)}
              className="flex-1 min-w-0 px-2.5 py-1.5 rounded-xl bg-slate-950 border border-slate-800 text-xs text-slate-300"
            >
              {LOCALE_OPTIONS.map((opt) => (
                <option key={opt.id} value={opt.id}>
                  🌐 {opt.label}
                </option>
              ))}
            </select>
            <button
              type="button"
              onClick={cycleTheme}
              title={tr(`主題：${theme}`, `Theme: ${theme}`, `テーマ: ${theme}`)}
              aria-label="Switch theme"
              className="p-2 rounded-xl bg-slate-950 border border-slate-800 text-slate-300 hover:text-emerald-400 transition"
            >
              {theme === 'light' ? <Sun className="w-3.5 h-3.5" /> : theme === 'system' ? <Monitor className="w-3.5 h-3.5" /> : <Moon className="w-3.5 h-3.5" />}
            </button>
            {passwordRequired && (
              <button
                type="button"
                onClick={handleLogout}
                title={tr('鎖定 / 登出', 'Lock / Sign out', 'ロック / ログアウト')}
                aria-label="Sign out"
                className="p-2 rounded-xl bg-slate-950 border border-slate-800 text-slate-300 hover:text-red-400 transition"
              >
                <LogOut className="w-3.5 h-3.5" />
              </button>
            )}
          </div>
        </div>
      </aside>

      {/* Mobile Top Bar */}
      <header className="md:hidden sticky top-0 z-30 bg-slate-950/85 backdrop-blur-md border-b border-slate-800/80 px-4 py-3 flex items-center justify-between">
        <div className="flex items-center gap-2 font-bold text-white">
          <Wallet className="w-5 h-5 text-emerald-400" />
          <span>MoneyEasy</span>
          {appVersion && (
            <span className="text-[10px] font-mono font-normal px-1.5 py-0.5 rounded bg-slate-800 text-slate-300">
              {appVersion}
            </span>
          )}
        </div>
        <div className="flex items-center gap-1.5">
          <button
            type="button"
            onClick={cycleTheme}
            aria-label="Switch theme"
            className="p-1.5 rounded-lg bg-slate-900 border border-slate-800 text-slate-300"
          >
            {theme === 'light' ? <Sun className="w-3.5 h-3.5" /> : theme === 'system' ? <Monitor className="w-3.5 h-3.5" /> : <Moon className="w-3.5 h-3.5" />}
          </button>
          <select
            aria-label="Language"
            value={lang}
            onChange={(e) => setLang(e.target.value as Locale)}
            className="px-2 py-1 rounded-lg bg-slate-900 border border-slate-800 text-[11px] text-slate-300"
          >
            {LOCALE_OPTIONS.map((opt) => (
              <option key={opt.id} value={opt.id}>
                {opt.label}
              </option>
            ))}
          </select>
          {passwordRequired && (
            <button
              type="button"
              onClick={handleLogout}
              aria-label="Sign out"
              className="p-1.5 rounded-lg bg-slate-900 border border-slate-800 text-slate-300 hover:text-red-400"
            >
              <LogOut className="w-3.5 h-3.5" />
            </button>
          )}
        </div>
      </header>

      {/* Main Content */}
      <main className="flex-1 md:pl-60 pb-24 md:pb-10">
        <div className="max-w-5xl mx-auto p-4 sm:p-6">
          {tab === 'dashboard' && (
            <DashboardPage
              refreshKey={refreshKey}
              onNavigate={(nextTab, opts) => {
                if (nextTab === 'inbox') {
                  setInboxInitialStatus(opts?.inboxStatus ?? '');
                }
                if (nextTab === 'transactions') {
                  setTxInitialCategoryId(opts?.txCategoryId ?? '');
                  setTxInitialMonth(opts?.txMonth ?? '');
                  setTxInitialFromDate(opts?.txFromDate ?? '');
                  setTxInitialToDate(opts?.txToDate ?? '');
                }
                setTab(nextTab, opts?.settingsTab);
              }}
              onOpenQuickAdd={openQuickAdd}
              onEditTx={openEditTx}
            />
          )}
          {tab === 'transactions' && (
            <TransactionsPage
              refreshKey={refreshKey}
              categories={categories}
              paymentMethods={settings?.general.payment_methods || []}
              commonTags={settings?.general.common_tags || []}
              defaultCurrency={settings?.general.default_currency || 'USD'}
              initialCategoryId={txInitialCategoryId}
              initialMonth={txInitialMonth}
              initialFromDate={txInitialFromDate}
              initialToDate={txInitialToDate}
              onEditTx={openEditTx}
              onRefresh={refreshAll}
              onOpenCSVImport={() => setTab('csv')}
            />
          )}
          <Suspense
            fallback={
              <div className="p-8 text-center text-sm text-slate-400">
                {tr('載入中...', 'Loading...', '読み込み中...')}
              </div>
            }
          >
            {tab === 'inbox' && settings && (
              <InboxPage
                refreshKey={refreshKey}
                apiKey={settings.security.api_key}
                defaultCurrency={settings.general.default_currency}
                categories={categories}
                initialStatus={inboxInitialStatus}
                onRescueEvent={openRescueEvent}
                onRefresh={refreshAll}
              />
            )}
            {tab === 'csv' && (
              <CSVImportPage
                categories={categories}
                onRefreshAll={refreshAll}
                onBack={() => setTab('transactions')}
              />
            )}
            {tab === 'settings' && settings && (
              <SettingsPage
                settings={settings}
                categories={categories}
                appVersion={appVersion}
                initialTab={settingsSubTab}
                onTabChange={(sub) => {
                  setSettingsSubTab(sub);
                  const hash = `#settings/${sub}`;
                  if (window.location.hash !== hash) window.location.hash = hash;
                }}
                onRefreshAll={refreshAll}
              />
            )}
          </Suspense>
        </div>
      </main>

      {/* Mobile Bottom Nav (4 high-frequency tabs + center Quick Add button) */}
      <nav className="md:hidden fixed bottom-0 inset-x-0 z-30 bg-slate-900/95 backdrop-blur-md border-t border-slate-800 pb-safe">
        <div className="grid grid-cols-5 items-center">
          {navItems.slice(0, 2).map((item) => {
            const Icon = item.icon;
            const active = isNavActive(item.id);
            return (
              <button
                key={item.id}
                onClick={() => setTab(item.id)}
                className={`flex flex-col items-center justify-center py-2.5 text-[11px] font-medium ${
                  active ? 'text-emerald-400' : 'text-slate-400'
                }`}
              >
                <Icon className="w-5 h-5 mb-0.5" />
                {item.label}
              </button>
            );
          })}

          {/* Center Quick Add Action */}
          <div className="flex justify-center">
            <button
              type="button"
              onClick={openQuickAdd}
              aria-label={t('action.quickAdd')}
              className="-mt-5 w-13 h-13 rounded-2xl bg-emerald-500 hover:bg-emerald-400 text-slate-950 shadow-lg shadow-emerald-500/30 border-4 border-slate-950 flex items-center justify-center transition active:scale-95"
            >
              <Plus className="w-6 h-6 stroke-[2.5]" />
            </button>
          </div>

          {navItems.slice(2).map((item) => {
            const Icon = item.icon;
            const active = isNavActive(item.id);
            return (
              <button
                key={item.id}
                onClick={() => setTab(item.id)}
                className={`relative flex flex-col items-center justify-center py-2.5 text-[11px] font-medium ${
                  active ? 'text-emerald-400' : 'text-slate-400'
                }`}
              >
                <span className="relative">
                  <Icon className="w-5 h-5 mb-0.5" />
                  {item.id === 'inbox' && needsReviewCount > 0 && (
                    <span className="absolute -top-1 -right-2.5 min-w-4 h-4 px-1 rounded-full bg-amber-500 text-slate-950 text-[9px] font-bold flex items-center justify-center leading-none">
                      {needsReviewCount > 99 ? '99+' : needsReviewCount}
                    </span>
                  )}
                </span>
                {item.label}
              </button>
            );
          })}
        </div>
      </nav>

      {/* Quick Add / Edit / Rescue Modal */}
      <QuickAddModal
        open={modalOpen}
        mode={modalMode}
        initial={modalInitial}
        categories={categories}
        paymentMethods={settings?.general.payment_methods || []}
        commonTags={settings?.general.common_tags || []}
        defaultCurrency={settings?.general.default_currency || 'USD'}
        onClose={() => setModalOpen(false)}
        onSubmit={handleModalSubmit}
        onDelete={handleModalDelete}
      />
    </div>
  );
}

export default App;
