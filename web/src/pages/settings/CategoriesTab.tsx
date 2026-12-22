import React, { useState } from 'react';
import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react';
import { api } from '../../api/client';
import { useI18n } from '../../i18n';
import type { Category } from '../../types';
import type { SettingsTabProps } from './types';

export const CategoriesTab: React.FC<SettingsTabProps> = ({ categories, flash, onRefreshAll }) => {
  const { tr } = useI18n();
  const [newCatName, setNewCatName] = useState('');
  const [newCatIcon, setNewCatIcon] = useState('🏷️');
  const [newCatColor, setNewCatColor] = useState('#10b981');
  const [newCatBudget, setNewCatBudget] = useState('');
  const [editingBudgetCatId, setEditingBudgetCatId] = useState<string | null>(null);
  const [editingBudgetVal, setEditingBudgetVal] = useState('');

  const moveCategory = async (index: number, delta: -1 | 1) => {
    const targetIdx = index + delta;
    if (targetIdx < 0 || targetIdx >= categories.length) return;
    const current = categories[index];
    const sibling = categories[targetIdx];
    const curOrder = current.sort_order ?? index + 1;
    const sibOrder = sibling.sort_order ?? targetIdx + 1;
    const nextCurOrder = curOrder === sibOrder ? targetIdx + 1 : sibOrder;
    const nextSibOrder = curOrder === sibOrder ? index + 1 : curOrder;
    await Promise.all([
      api.updateCategory(current.id, { ...current, sort_order: nextCurOrder }),
      api.updateCategory(sibling.id, { ...sibling, sort_order: nextSibOrder }),
    ]);
    onRefreshAll();
  };

  const addCategory = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newCatName.trim()) return;
    await api.createCategory({
      name: newCatName.trim(),
      icon: newCatIcon.trim() || '🏷️',
      color: newCatColor,
      budget_monthly: Number(newCatBudget) || 0,
      sort_order: categories.length + 1,
    });
    setNewCatName('');
    setNewCatBudget('');
    onRefreshAll();
    flash(tr('✅ 已新增分類', '✅ Category added', '✅ カテゴリを追加しました'));
  };

  const startEditCategoryBudget = (c: Category) => {
    setEditingBudgetCatId(c.id);
    setEditingBudgetVal(String(c.budget_monthly || 0));
  };

  const saveCategoryBudget = async (c: Category) => {
    const budget = Number(editingBudgetVal);
    if (Number.isNaN(budget) || budget < 0) return;
    await api.updateCategory(c.id, { ...c, budget_monthly: budget });
    setEditingBudgetCatId(null);
    onRefreshAll();
    flash(tr('✅ 已更新分類預算', '✅ Category budget updated', '✅ カテゴリ予算を更新しました'));
  };

  const removeCategory = async (id: string) => {
    if (!confirm(tr('確定刪除此分類？', 'Delete this category?', 'このカテゴリを削除しますか？'))) return;
    await api.deleteCategory(id);
    onRefreshAll();
  };

  return (
    <div className="space-y-4">
      <div className="p-4 rounded-2xl bg-slate-900 border border-slate-800 space-y-3">
        <h2 className="text-sm font-semibold text-white">{tr('支出分類與每月預算', 'Categories & Monthly Budgets', 'カテゴリ・月間予算')}</h2>
        <form onSubmit={addCategory} className="flex flex-wrap gap-2">
          <input
            type="text"
            placeholder="Emoji"
            value={newCatIcon}
            onChange={(e) => setNewCatIcon(e.target.value)}
            className="w-16 px-2.5 py-2 rounded-xl bg-slate-950 border border-slate-700 text-center text-sm"
          />
          <input
            type="text"
            placeholder={tr('分類名稱 (e.g. 咖啡)', 'Category name (e.g. Coffee)', 'カテゴリ名 (例: カフェ)')}
            value={newCatName}
            onChange={(e) => setNewCatName(e.target.value)}
            className="flex-1 min-w-36 px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
          <input
            type="number"
            placeholder={tr('月預算 (可留空)', 'Monthly budget (optional)', '月間予算 (任意)')}
            value={newCatBudget}
            onChange={(e) => setNewCatBudget(e.target.value)}
            className="w-32 px-3 py-2 rounded-xl bg-slate-950 border border-slate-700 text-sm text-white"
          />
          <input
            type="color"
            value={newCatColor}
            onChange={(e) => setNewCatColor(e.target.value)}
            className="w-11 h-9 rounded-xl bg-slate-950 border border-slate-700 p-1"
          />
          <button
            type="submit"
            className="flex items-center gap-1 px-3.5 py-2 rounded-xl bg-emerald-500 text-slate-950 font-semibold text-xs"
          >
            <Plus className="w-4 h-4" /> {tr('新增', 'Add', '追加')}
          </button>
        </form>
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
          {categories.map((c, idx) => (
            <div
              key={c.id}
              className="px-3 py-2 rounded-xl bg-slate-950 border border-slate-800 space-y-2"
            >
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-2 min-w-0">
                  <span>{c.icon}</span>
                  <span className="w-2.5 h-2.5 rounded-full shrink-0" style={{ backgroundColor: c.color }} />
                  <span className="text-sm text-slate-200 truncate">{c.name}</span>
                  {c.budget_monthly > 0 && editingBudgetCatId !== c.id && (
                    <span className="text-[11px] text-slate-400">
                      ({tr('預算', 'Budget', '予算')} {c.budget_monthly.toLocaleString()})
                    </span>
                  )}
                </div>
                <div className="flex items-center gap-1 shrink-0">
                  <button
                    type="button"
                    disabled={idx === 0}
                    aria-label="Move category up"
                    onClick={() => moveCategory(idx, -1)}
                    className="p-1 text-slate-500 hover:text-slate-200 disabled:opacity-30"
                  >
                    <ArrowUp className="w-3.5 h-3.5" />
                  </button>
                  <button
                    type="button"
                    disabled={idx === categories.length - 1}
                    aria-label="Move category down"
                    onClick={() => moveCategory(idx, 1)}
                    className="p-1 text-slate-500 hover:text-slate-200 disabled:opacity-30"
                  >
                    <ArrowDown className="w-3.5 h-3.5" />
                  </button>
                  <button
                    type="button"
                    onClick={() => startEditCategoryBudget(c)}
                    className="px-2 py-0.5 rounded text-[11px] bg-slate-800 text-slate-300 hover:text-white"
                  >
                    {tr('預算', 'Budget', '予算')}
                  </button>
                  <button
                    type="button"
                    aria-label="Delete category"
                    onClick={() => removeCategory(c.id)}
                    className="p-1 text-slate-500 hover:text-red-400"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
              {editingBudgetCatId === c.id && (
                <div className="flex items-center gap-1.5 pt-1 border-t border-slate-800/80">
                  <input
                    type="number"
                    min={0}
                    step="any"
                    value={editingBudgetVal}
                    onChange={(e) => setEditingBudgetVal(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        e.preventDefault();
                        saveCategoryBudget(c);
                      }
                    }}
                    placeholder={tr('0 = 不設上限', '0 = No limit', '0 = 上限なし')}
                    className="flex-1 min-w-0 px-2 py-1 rounded-lg bg-slate-900 border border-slate-700 text-xs text-white"
                  />
                  <button
                    type="button"
                    onClick={() => saveCategoryBudget(c)}
                    className="px-2.5 py-1 rounded-lg bg-emerald-500 text-slate-950 font-semibold text-[11px] hover:bg-emerald-400"
                  >
                    {tr('儲存', 'Save', '保存')}
                  </button>
                  <button
                    type="button"
                    onClick={() => setEditingBudgetCatId(null)}
                    className="px-2 py-1 rounded-lg bg-slate-800 text-slate-300 text-[11px] hover:bg-slate-700"
                  >
                    {tr('取消', 'Cancel', 'キャンセル')}
                  </button>
                </div>
              )}
            </div>
          ))}
        </div>
      </div>
    </div>
  );
};
