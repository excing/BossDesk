import React, { useEffect, useState } from 'react';
import { Paperclip, X } from 'lucide-react';
import { useI18n } from '../../../app/providers/I18nProvider';
import type { AgentView, StoredFile, TaskListItem, TaskPriority } from '../../../shared/contract/types';
import { formatBytes, fromDateTimeLocalInput } from '../../../shared/format/date';
import { uploadFile } from '../../../shared/http/client';
import { Button, Field, Input, Select, Textarea } from '../../../shared/ui/Controls';
import { Modal } from '../../../shared/ui/Modal';
import { createTask } from '../api';

export interface TaskCreateModalProps {
  open: boolean;
  agents: AgentView[];
  existingTasks: TaskListItem[];
  onClose: () => void;
  onCreated: (taskId: string) => void;
}

export const TaskCreateModal: React.FC<TaskCreateModalProps> = ({
  open,
  agents,
  existingTasks,
  onClose,
  onCreated,
}) => {
  const { t } = useI18n();
  const [title, setTitle] = useState('');
  const [description, setDescription] = useState('');
  const [priority, setPriority] = useState<TaskPriority>('medium');
  const [assigneeId, setAssigneeId] = useState('');
  const [dueAtInput, setDueAtInput] = useState('');
  const [predIds, setPredIds] = useState<string[]>([]);
  const [uploadedFiles, setUploadedFiles] = useState<StoredFile[]>([]);
  const [uploading, setUploading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');

  useEffect(() => {
    if (!open) return;
    setTitle('');
    setDescription('');
    setPriority('medium');
    setAssigneeId('');
    setDueAtInput('');
    setPredIds([]);
    setUploadedFiles([]);
    setErrorMsg('');
  }, [open]);

  const handleUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setUploading(true);
    setErrorMsg('');
    try {
      const saved = await uploadFile(file);
      setUploadedFiles(prev => [...prev, saved]);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : t('common.errorFallback'));
    } finally {
      setUploading(false);
    }
  };

  const togglePred = (id: string) => {
    setPredIds(prev => (prev.includes(id) ? prev.filter(x => x !== id) : [...prev, id]));
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setErrorMsg('');
    try {
      const created = await createTask({
        title: title.trim(),
        description: description.trim(),
        priority,
        assignee_id: assigneeId || null,
        due_at: fromDateTimeLocalInput(dueAtInput),
        predecessor_task_ids: predIds,
        context_file_ids: uploadedFiles.map(f => f.id),
      });
      onCreated(created.id);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : t('common.errorFallback'));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal open={open} onClose={onClose} title={t('tasks.create')} maxWidthClass="max-w-2xl">
      <form className="space-y-4" onSubmit={handleSubmit}>
        <Field label={t('tasks.fieldTitle')}>
          <Input value={title} onChange={e => setTitle(e.target.value)} required autoFocus />
        </Field>

        <Field label={t('tasks.fieldDescription')}>
          <Textarea value={description} onChange={e => setDescription(e.target.value)} />
        </Field>

        <div className="grid gap-4 sm:grid-cols-3">
          <Field label={t('tasks.fieldPriority')}>
            <Select value={priority} onChange={e => setPriority(e.target.value as TaskPriority)}>
              <option value="low">{t('tasks.priority.low')}</option>
              <option value="medium">{t('tasks.priority.medium')}</option>
              <option value="high">{t('tasks.priority.high')}</option>
              <option value="urgent">{t('tasks.priority.urgent')}</option>
            </Select>
          </Field>

          <Field label={t('tasks.fieldAssignee')}>
            <Select value={assigneeId} onChange={e => setAssigneeId(e.target.value)}>
              <option value="">{t('tasks.autoDispatch')}</option>
              {agents
                .filter(a => a.status !== 'disabled')
                .map(a => (
                  <option key={a.id} value={a.id}>
                    {a.name}
                  </option>
                ))}
            </Select>
          </Field>

          <Field label={t('tasks.fieldDueAt')}>
            <Input type="datetime-local" value={dueAtInput} onChange={e => setDueAtInput(e.target.value)} />
          </Field>
        </div>

        {existingTasks.length > 0 ? (
          <div className="space-y-1.5">
            <span className="block text-xs font-medium text-muted">{t('tasks.fieldPredecessors')}</span>
            <div className="max-h-32 space-y-1 overflow-y-auto rounded-lg border border-line p-2">
              {existingTasks.map(item => (
                <label key={item.id} className="flex cursor-pointer items-center gap-2 rounded px-2 py-1 hover:bg-subtle">
                  <input
                    type="checkbox"
                    checked={predIds.includes(item.id)}
                    onChange={() => togglePred(item.id)}
                    className="h-4 w-4 rounded border-line text-accent focus:ring-accent"
                  />
                  <span className="font-mono text-xs text-muted">#{item.seq_no}</span>
                  <span className="truncate text-xs text-ink">{item.title}</span>
                </label>
              ))}
            </div>
          </div>
        ) : null}

        <div className="space-y-2">
          <span className="block text-xs font-medium text-muted">{t('tasks.fieldAttachments')}</span>
          <div className="flex flex-wrap items-center gap-2">
            <label className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border border-line bg-surface px-2.5 text-xs font-medium text-ink hover:bg-subtle">
              <Paperclip className="h-3.5 w-3.5" />
              <span>{uploading ? t('common.uploading') : t('common.upload')}</span>
              <input type="file" className="sr-only" onChange={e => void handleUpload(e)} disabled={uploading} />
            </label>
            {uploadedFiles.map(f => (
              <span
                key={f.id}
                className="inline-flex items-center gap-1.5 rounded-md border border-line bg-subtle px-2 py-1 text-xs text-ink"
              >
                <span className="max-w-[160px] truncate">{f.original_name}</span>
                <span className="text-muted">({formatBytes(f.size_bytes)})</span>
                <button
                  type="button"
                  onClick={() => setUploadedFiles(prev => prev.filter(x => x.id !== f.id))}
                  className="text-muted hover:text-ink"
                >
                  <X className="h-3 w-3" />
                </button>
              </span>
            ))}
          </div>
        </div>

        {errorMsg ? <p className="text-xs text-danger">{errorMsg}</p> : null}

        <div className="flex justify-end gap-2 pt-2">
          <Button variant="secondary" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" variant="primary" loading={saving} disabled={uploading}>
            {saving ? t('common.saving') : t('common.create')}
          </Button>
        </div>
      </form>
    </Modal>
  );
};
