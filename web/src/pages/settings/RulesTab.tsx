import React, { useEffect, useState } from 'react';
import { ChevronDown, Pencil, Play, Trash2 } from 'lucide-react';
import { api } from '../../api/client';
import { useI18n } from '../../i18n';
import type { Rule, TxType } from '../../types';
import type { SettingsTabProps } from './types';

export const RulesTab: React.FC<SettingsTabProps> = ({ categories, flash }) => {
  const { t, tr } = useI18n();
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
    rule_type: 'keyword_blacklist' as 'keyword_blacklist' | 'app_whitelist' | 'app_blacklist' | 'categorize',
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

  const loadRules = async () => {
    setRules(await api.listRules());
  };

  useEffect(() => {
    loadRules().catch(() => {});
  }, []);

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
        tags: newRule.tags ? newRule.tags.split(',').map((s) => s.trim()).filter(Boolean) : undefined,
        tx_type: newRule.tx_type || undefined,
        reason: newRule.reason || undefined,
      },
    };
    if (editingRuleId) {
      const current = rules.find((r) => r.id === editingRuleId);
      await api.updateRule(editingRuleId, { ...payload, enabled: current?.enabled ?? true });
      setEditingRuleId(null);
      flash(tr('✅ 已更新規則', '✅ Rule updated', '✅ ルールを更新しました'));
    } else {
      await api.createRule({ ...payload, enabled: true });
      flash(tr('✅ 已新增規則', '✅ Rule added', '✅ ルールを追加しました'));
    }
    setNewRule(emptyRuleForm());
    await loadRules();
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
      setRuleTestResult(await api.testRules(ruleTestInput));
    } catch (err) {
      flash(`${tr('❌ 測試失敗：', '❌ Test failed: ', '❌ テスト失敗: ')}${(err as Error).message}`);
    } finally {
      setRuleTesting(false);
    }
  };

  const toggleRule = async (r: Rule) => {
    await api.updateRule(r.id, { ...r, enabled: !r.enabled });
    await loadRules();
  };

  const deleteRule = async (id: string) => {
    await api.deleteRule(id);
    await loadRules();
  };

  return (
    <div className="space-y-4">
      <form onSubmit={addRule} className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
        <div className="flex items-center justify-between gap-2">
          <h2 className="text-sm font-semibold text-white">
            {editingRuleId
              ? tr('編輯過濾 / 自動分類規則', 'Edit Filter / Categorize Rule', 'ルールを編集')
              : tr('新增過濾 / 自動分類規則', 'Add Filter / Categorize Rule', 'フィルタ・自動分類ルールを追加')}
          </h2>
          {editingRuleId && (
            <button type="button" onClick={cancelEditRule} className="text-xs text-slate-400 hover:text-white">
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
            onChange={(e) => setNewRule({ ...newRule, rule_type: e.target.value as typeof newRule.rule_type })}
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
              onChange={(e) => setNewRule({ ...newRule, scope: e.target.value as typeof newRule.scope })}
              className="flex-1 px-2.5 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
            >
              <option value="all">{tr('全部來源', 'All Sources', '全ソース')}</option>
              <option value="push">Push</option>
              <option value="email">Email</option>
            </select>
            <select
              value={newRule.match_type}
              onChange={(e) => setNewRule({ ...newRule, match_type: e.target.value as typeof newRule.match_type })}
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
                <span className="px-2 py-0.5 rounded bg-slate-800 text-[11px] text-sky-300">{r.rule_type}</span>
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
                  r.enabled ? 'bg-emerald-500/20 text-emerald-300' : 'bg-slate-800 text-slate-500'
                }`}
              >
                {r.enabled ? tr('啟用中', 'Enabled', '有効') : tr('已停用', 'Disabled', '無効')}
              </button>
              <button onClick={() => deleteRule(r.id)} className="p-1.5 text-slate-500 hover:text-red-400">
                <Trash2 className="w-4 h-4" />
              </button>
            </div>
          </div>
        ))}
      </div>
    </div>
  );
};
