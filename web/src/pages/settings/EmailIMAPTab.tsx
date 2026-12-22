import React, { useEffect, useState } from 'react';
import { ChevronDown, Copy, Mail, Pencil, Plus, RefreshCw, Trash2 } from 'lucide-react';
import { api } from '../../api/client';
import { useI18n } from '../../i18n';
import { copyText } from '../../utils/clipboard';
import type { IMAPAccount } from '../../types';
import type { SettingsTabProps } from './types';

export const EmailIMAPTab: React.FC<SettingsTabProps> = ({ settings, flash, onRefreshAll }) => {
  const { tr } = useI18n();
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

  useEffect(() => {
    if (settings.email) {
      setEmailCfg(settings.email);
      setSenderWhitelistText((settings.email.sender_whitelist || []).join(', '));
      setSubjectKeywordsText((settings.email.subject_keywords || []).join(', '));
    }
  }, [settings.email]);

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
    sender_whitelist: senderWhitelistText.split(',').map((s) => s.trim()).filter(Boolean),
    subject_keywords: subjectKeywordsText.split(',').map((s) => s.trim()).filter(Boolean),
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
      sender_whitelist: accForm.senderWhitelist.split(',').map((s) => s.trim()).filter(Boolean),
      subject_keywords: accForm.subjectKeywords.split(',').map((s) => s.trim()).filter(Boolean),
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
      if (res.folders && res.folders.length > 0) setImapFolders(res.folders);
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

  if (!emailCfg) return null;

  return (
    <div className="space-y-4">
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

      {showAccountForm && (
        <form onSubmit={submitAccountForm} className="p-4 rounded-2xl bg-slate-900 border border-emerald-500/40 space-y-3.5">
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
                      setAccForm({ ...accForm, presetId: p.id, host: p.host || accForm.host, port: p.port })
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
              <label className="block text-xs text-slate-400 mb-1">{tr('信箱顯示名稱', 'Display Name', '表示名')}</label>
              <input
                type="text"
                placeholder={tr('例如：個人 Gmail / 銀行專用信箱', 'e.g. Personal Gmail / Bank Alerts', '例：個人 Gmail / 銀行通知用')}
                value={accForm.name}
                onChange={(e) => setAccForm({ ...accForm, name: e.target.value })}
                className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
              />
            </div>
            <div>
              <label className="block text-xs text-slate-400 mb-1">{tr('監控資料夾 / Gmail Label', 'Folder / Gmail Label', 'フォルダ / Gmail ラベル')}</label>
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
              <label className="block text-xs text-slate-400 mb-1">{tr('Email 帳號 *', 'Email Address / Username *', 'メールアドレス *')}</label>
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
              <label className="block text-xs text-slate-400 mb-1">{tr('應用程式密碼 (App Password)', 'App Password', 'アプリパスワード')}</label>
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

          <details className="group pt-2 border-t border-slate-800/80">
            <summary className="cursor-pointer list-none flex items-center justify-between text-xs text-slate-400 hover:text-slate-200">
              <span>{tr('進階：覆寫此信箱專屬過濾條件（留空則沿用全域過濾）', 'Advanced: Per-mailbox filter overrides (blank = inherit global)', '詳細：このメールボックス専用のフィルタ設定（空欄＝共通設定）')}</span>
              <ChevronDown className="w-3.5 h-3.5 transition-transform group-open:rotate-180" />
            </summary>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5 mt-2.5">
              <div>
                <label className="block text-xs text-slate-400 mb-1">{tr('專屬寄件人白名單（逗號分隔）', 'Sender Whitelist Override', '差出人ホワイトリスト上書き')}</label>
                <input
                  type="text"
                  placeholder="alerts@bank.com, card-alerts"
                  value={accForm.senderWhitelist}
                  onChange={(e) => setAccForm({ ...accForm, senderWhitelist: e.target.value })}
                  className="w-full px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
                />
              </div>
              <div>
                <label className="block text-xs text-slate-400 mb-1">{tr('專屬主旨關鍵字（逗號分隔）', 'Subject Keywords Override', '件名キーワード上書き')}</label>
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
              <div key={acc.id} className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-2.5">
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
                        acc.enabled ? 'bg-emerald-500/20 text-emerald-300' : 'bg-slate-800 text-slate-500'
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

      <form onSubmit={saveEmail} className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
        <h3 className="text-sm font-semibold text-white">
          {tr('全域輪詢與電郵過濾設定', 'Global Polling & Filter Rules', '共通ポーリング・フィルタ設定')}
        </h3>
        <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
          <div>
            <label className="block text-xs text-slate-400 mb-1">{tr('輪詢間隔（分鐘）', 'Poll Interval (minutes)', 'チェック間隔（分）')}</label>
            <input
              type="number"
              min={1}
              value={emailCfg.poll_interval_minutes}
              onChange={(e) => setEmailCfg({ ...emailCfg, poll_interval_minutes: Number(e.target.value) })}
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
                copyText(`${window.location.origin}/api/v1/ingest/email`);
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
  );
};
