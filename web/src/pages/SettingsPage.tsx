import React, { useEffect, useRef, useState } from 'react';
import {
  ArrowLeft,
  Bell,
  Bot,
  CalendarClock,
  ChevronRight,
  FileSpreadsheet,
  Filter,
  GitMerge,
  HardDrive,
  Mail,
  Repeat,
  Sliders,
  Smartphone,
  Sparkles,
  Tags,
} from 'lucide-react';
import { useI18n } from '../i18n';
import type { AllSettings, Category } from '../types';
import { BackupTab } from './settings/BackupTab';
import { CategoriesTab } from './settings/CategoriesTab';
import { CSVProfilesTab } from './settings/CSVProfilesTab';
import { DedupTab } from './settings/DedupTab';
import { EmailIMAPTab } from './settings/EmailIMAPTab';
import { GeneralTab } from './settings/GeneralTab';
import { LLMTab } from './settings/LLMTab';
import { NotificationsTab } from './settings/NotificationsTab';
import { PromptsTab } from './settings/PromptsTab';
import { PushTab } from './settings/PushTab';
import { RecurringTab } from './settings/RecurringTab';
import { ReportsTab } from './settings/ReportsTab';
import { RulesTab } from './settings/RulesTab';
import type { SettingsTab } from './settings/types';

interface SettingsPageProps {
  settings: AllSettings;
  categories: Category[];
  appVersion?: string;
  initialTab?: string;
  onTabChange?: (tab: string) => void;
  onRefreshAll: () => void;
}

export const SettingsPage: React.FC<SettingsPageProps> = ({
  settings,
  categories,
  appVersion,
  initialTab,
  onTabChange,
  onRefreshAll,
}) => {
  const { t } = useI18n();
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

  const flash = (text: string) => {
    setMsg(text);
    if (toastTimerRef.current !== null) window.clearTimeout(toastTimerRef.current);
    toastTimerRef.current = window.setTimeout(() => {
      setMsg('');
      toastTimerRef.current = null;
    }, 3500);
  };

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
  const tabProps = { settings, categories, flash, onRefreshAll };

  return (
    <div className="space-y-5">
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

      {msg && (
        <div
          className={`fixed bottom-20 md:bottom-6 right-4 z-50 max-w-sm px-4 py-2.5 rounded-xl bg-slate-900/95 backdrop-blur-md shadow-xl shadow-black/40 text-xs font-medium border ${
            msg.startsWith('❌') ? 'text-red-300 border-red-500/40' : 'text-emerald-300 border-emerald-500/40'
          }`}
        >
          {msg}
        </div>
      )}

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

      <div className="grid grid-cols-1 lg:grid-cols-[220px_1fr] gap-6 items-start">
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

        <div className={`min-w-0 space-y-4 ${mobileShowMenu ? 'hidden lg:block' : 'block'}`}>
          {activeNavItem && (
            <>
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
              <div className="hidden lg:flex items-center gap-2 pb-1 border-b border-slate-800/80">
                <activeNavItem.icon className="w-4 h-4 text-emerald-400" />
                <h2 className="text-base font-semibold text-white">{activeNavItem.label}</h2>
              </div>
            </>
          )}

          {tab === 'general' && <GeneralTab {...tabProps} />}
          {tab === 'categories' && <CategoriesTab {...tabProps} />}
          {tab === 'recurring' && <RecurringTab {...tabProps} />}
          {tab === 'push' && <PushTab {...tabProps} />}
          {tab === 'email' && <EmailIMAPTab {...tabProps} />}
          {tab === 'csv' && <CSVProfilesTab {...tabProps} />}
          {tab === 'rules' && <RulesTab {...tabProps} />}
          {tab === 'dedup' && <DedupTab {...tabProps} />}
          {tab === 'llm' && <LLMTab {...tabProps} onOpenPrompts={() => setTab('prompts')} />}
          {tab === 'prompts' && <PromptsTab {...tabProps} />}
          {tab === 'notify' && <NotificationsTab {...tabProps} />}
          {tab === 'reports' && <ReportsTab {...tabProps} onOpenNotify={() => setTab('notify')} />}
          {tab === 'backup' && <BackupTab {...tabProps} />}
        </div>
      </div>
    </div>
  );
};
