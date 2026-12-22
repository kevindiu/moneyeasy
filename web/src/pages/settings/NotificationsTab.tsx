import React, { useEffect, useState } from 'react';
import { Pencil, Trash2 } from 'lucide-react';
import { api } from '../../api/client';
import { useI18n } from '../../i18n';
import type { ChannelConfig, NotificationChannel, NotificationTargetMeta } from '../../types';
import { ALL_EVENTS, type SettingsTabProps } from './types';

export const NotificationsTab: React.FC<SettingsTabProps> = ({ flash }) => {
  const { tr } = useI18n();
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

  const loadChannels = async () => {
    const [ch, chTypes] = await Promise.all([api.listChannels(), api.listChannelTypes()]);
    setChannels(ch);
    setTargetTypes(chTypes);
  };

  useEffect(() => {
    loadChannels().catch(() => {});
  }, []);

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
        await api.updateChannel(editingChannelId, { ...payload, enabled: current?.enabled ?? true });
        setEditingChannelId(null);
        flash(tr('✅ 已更新通知目標', '✅ Notification target updated', '✅ 通知ターゲットを更新しました'));
      } else {
        await api.createChannel({ ...payload, enabled: true });
        flash(tr('✅ 已新增通知目標', '✅ Notification target added', '✅ 通知ターゲットを追加しました'));
      }
      setNewChannel(emptyChannelForm(targetTypes[0]?.type || 'telegram'));
      await loadChannels();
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
    await loadChannels();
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
    await loadChannels();
  };

  return (
    <div className="space-y-4">
      <form onSubmit={addChannel} className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
        <div className="flex items-center justify-between gap-2">
          <h2 className="text-sm font-semibold text-white">
            {editingChannelId
              ? tr('編輯通知目標 (Notification Target)', 'Edit Notification Target', '通知ターゲットを編集')
              : tr('新增通知目標 (Notification Target)', 'Add Notification Target', '通知ターゲットを追加')}
          </h2>
          {editingChannelId && (
            <button type="button" onClick={cancelEditChannel} className="text-xs text-slate-400 hover:text-white">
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
              {activeMeta.description && <div className="text-xs text-slate-400">{activeMeta.description}</div>}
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
            onChange={(e) => setNewChannel({ ...newChannel, ignore_rule_skips: e.target.checked })}
          />
          {tr('黑名單規則自動 Skip 靜音（只通知 LLM Skip，避免廣告推播洗版）', 'Mute blacklist rule skips (only notify on LLM skips to reduce noise)', 'ブラックリストによるスキップ通知をミュート')}
        </label>

        {newChannel.type === 'telegram' && (
          <label className="flex items-center gap-2 text-xs text-emerald-300">
            <input
              type="checkbox"
              checked={newChannel.interactive_bot}
              onChange={(e) => setNewChannel({ ...newChannel, interactive_bot: e.target.checked })}
            />
            {tr('啟用雙向互動 Bot（通知附帶「改分類 / 刪除 / 補記」按鈕，且可直接傳訊息記數及查 /today /week /month）', 'Enable interactive Telegram Bot (inline action buttons + natural-language quick entry & /today /week /month)', '双方向インタラクティブBotを有効化（インラインボタン・テキスト記帳・コマンド対応）')}
          </label>
        )}

        <div className="grid grid-cols-1 sm:grid-cols-3 gap-2 pt-1">
          <div>
            <label className="block text-[11px] text-slate-400 mb-1">{tr('最低通知金額 (0 = 全部)', 'Min Amount (0 = All)', '最小通知金額 (0 = 全て)')}</label>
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
            <label className="block text-[11px] text-slate-400 mb-1">{tr('靜音開始 (HH:MM)', 'Quiet Hours Start', 'おやすみ開始 (HH:MM)')}</label>
            <input
              type="time"
              value={newChannel.quiet_hours_start}
              onChange={(e) => setNewChannel({ ...newChannel, quiet_hours_start: e.target.value })}
              className="w-full px-3 py-1.5 rounded-xl bg-slate-950 border border-slate-700 text-xs text-white"
            />
          </div>
          <div>
            <label className="block text-[11px] text-slate-400 mb-1">{tr('靜音結束 (HH:MM)', 'Quiet Hours End', 'おやすみ終了 (HH:MM)')}</label>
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
            {editingChannelId
              ? tr('儲存 Channel 修改', 'Save Target Changes', 'ターゲットを更新')
              : tr('新增通知 Channel', 'Add Notification Target', '通知ターゲットを追加')}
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
                <span className="px-2 py-0.5 rounded bg-slate-800 text-[11px] uppercase text-sky-300">{ch.type}</span>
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
                  ch.enabled ? 'bg-emerald-500/20 text-emerald-300' : 'bg-slate-800 text-slate-500'
                }`}
              >
                {ch.enabled ? tr('● 已啟用', '● Enabled', '● 有効') : tr('○ 已停用', '○ Disabled', '○ 無効')}
              </button>
              <button onClick={() => deleteChannel(ch.id)} className="p-1.5 text-slate-500 hover:text-red-400">
                <Trash2 className="w-4 h-4" />
              </button>
            </div>
          </div>
        ))}
      </div>
    </div>
  );
};
