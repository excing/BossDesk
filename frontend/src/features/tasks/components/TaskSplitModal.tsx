import React, { useEffect, useState } from 'react';
import { Plus, Trash2 } from 'lucide-react';
import { useI18n } from '../../../app/providers/I18nProvider';
import type { AgentView, TaskPriority } from '../../../shared/contract/types';
import { Button, Field, Input, Select, Textarea } from '../../../shared/ui/Controls';
import { Modal } from '../../../shared/ui/Modal';
import { splitTask } from '../api';

interface SubtaskDraft {
  title: string;
  description: string;
  priority: TaskPriority;
  assignee_id: string;
  predecessor_step_indices: number[];
}

export interface TaskSplitModalProps {
  open: boolean;
  taskId: string;
  agents: AgentView[];
  onClose: () => void;
  onSplit: () => void;
}

const emptyDraft = (defaultAssignee: string): SubtaskDraft => ({
  title: '',
  description: '',
  priority: 'medium',
  assignee_id: defaultAssignee,
  predecessor_step_indices: [],
});

export const TaskSplitModal: React.FC<TaskSplitModalProps> = ({ open, taskId, agents, onClose, onSplit }) => {
  const { t } = useI18n();
  const enabledAgents = agents.filter(a => a.status !== 'disabled');
  const firstAgentId = enabledAgents[0]?.id || '';

  const [rows, setRows] = useState<SubtaskDraft[]>([emptyDraft(firstAgentId)]);
  const [saving, setSaving] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');

  useEffect(() => {
    if (!open) return;
    setRows([emptyDraft(firstAgentId)]);
    setErrorMsg('');
  }, [firstAgentId, open]);

  const updateRow = (idx: number, patch: Partial<SubtaskDraft>) => {
    setRows(prev => prev.map((row, i) => (i === idx ? { ...row, ...patch } : row)));
  };

  const toggleStepPred = (rowIdx: number, stepIdx: number) => {
    const current = rows[rowIdx].predecessor_step_indices;
    const next = current.includes(stepIdx)
      ? current.filter(i => i !== stepIdx)
      : [...current, stepIdx];
    updateRow(rowIdx, { predecessor_step_indices: next });
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setErrorMsg('');
    try {
      await splitTask(
        taskId,
        rows.map(r => ({
          title: r.title.trim(),
          description: r.description.trim(),
          priority: r.priority,
          assignee_id: r.assignee_id,
          due_at: null,
          predecessor_task_ids: [],
          predecessor_step_indices: r.predecessor_step_indices,
          context_file_ids: [],
        })),
      );
      onSplit();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : t('common.errorFallback'));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal open={open} onClose={onClose} title={t('tasks.split')} maxWidthClass="max-w-2xl">
      <form className="space-y-4" onSubmit={handleSubmit}>
        <div className="space-y-3">
          {rows.map((row, idx) => (
            <div key={idx} className="space-y-3 rounded-lg border border-line bg-canvas p-3.5">
              <div className="flex items-center justify-between">
                <span className="font-mono text-xs font-medium text-muted">#{idx + 1}</span>
                {rows.length > 1 ? (
                  <Button
                    size="sm"
                    variant="ghost"
                    className="text-danger"
                    onClick={() => setRows(prev => prev.filter((_, i) => i !== idx))}
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </Button>
                ) : null}
              </div>

              <div className="grid gap-3 sm:grid-cols-3">
                <Field label={t('tasks.fieldTitle')} className="sm:col-span-2">
                  <Input
                    value={row.title}
                    onChange={e => updateRow(idx, { title: e.target.value })}
                    required
                  />
                </Field>
                <Field label={t('tasks.fieldPriority')}>
                  <Select
                    value={row.priority}
                    onChange={e => updateRow(idx, { priority: e.target.value as TaskPriority })}
                  >
                    <option value="low">{t('tasks.priority.low')}</option>
                    <option value="medium">{t('tasks.priority.medium')}</option>
                    <option value="high">{t('tasks.priority.high')}</option>
                    <option value="urgent">{t('tasks.priority.urgent')}</option>
                  </Select>
                </Field>
              </div>

              <Field label={t('tasks.filterAssignee')}>
                <Select
                  value={row.assignee_id}
                  onChange={e => updateRow(idx, { assignee_id: e.target.value })}
                  required
                >
                  {enabledAgents.map(a => (
                    <option key={a.id} value={a.id}>
                      {a.name}
                    </option>
                  ))}
                </Select>
              </Field>

              <Field label={t('tasks.fieldDescription')}>
                <Textarea
                  value={row.description}
                  onChange={e => updateRow(idx, { description: e.target.value })}
                />
              </Field>

              {idx > 0 ? (
                <div className="space-y-1">
                  <span className="block text-xs font-medium text-muted">{t('tasks.splitStepPredecessors')}</span>
                  <div className="flex flex-wrap gap-2">
                    {rows.slice(0, idx).map((prevRow, prevIdx) => (
                      <label key={prevIdx} className="flex cursor-pointer items-center gap-1.5 rounded border border-line bg-surface px-2 py-1 text-xs">
                        <input
                          type="checkbox"
                          checked={row.predecessor_step_indices.includes(prevIdx)}
                          onChange={() => toggleStepPred(idx, prevIdx)}
                          className="h-3.5 w-3.5 rounded border-line text-accent"
                        />
                        <span>#{prevIdx + 1} {prevRow.title}</span>
                      </label>
                    ))}
                  </div>
                </div>
              ) : null}
            </div>
          ))}
        </div>

        <Button
          size="sm"
          variant="secondary"
          onClick={() => setRows(prev => [...prev, emptyDraft(firstAgentId)])}
        >
          <Plus className="h-3.5 w-3.5" />
          <span>{t('tasks.splitAddRow')}</span>
        </Button>

        {errorMsg ? <p className="text-xs text-danger">{errorMsg}</p> : null}

        <div className="flex justify-end gap-2 pt-2">
          <Button variant="secondary" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" variant="primary" loading={saving}>
            {saving ? t('common.saving') : t('common.confirm')}
          </Button>
        </div>
      </form>
    </Modal>
  );
};
