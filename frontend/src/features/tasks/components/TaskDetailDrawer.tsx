import React, { useCallback, useEffect, useState } from 'react';
import { Download, GitBranch, Paperclip, Send, Split, UserCheck, X, XCircle } from 'lucide-react';
import { useI18n } from '../../../app/providers/I18nProvider';
import type { AgentView, StoredFile, TaskDetail, TaskListItem } from '../../../shared/contract/types';
import { formatBytes, formatTimestamp } from '../../../shared/format/date';
import { downloadAuthenticatedFile, uploadFile } from '../../../shared/http/client';
import { Badge } from '../../../shared/ui/Badge';
import { Button, ErrorBanner, LoadingSpinner, Select, Textarea } from '../../../shared/ui/Controls';
import { Modal } from '../../../shared/ui/Modal';
import { REVIEW_STATUS_META, TASK_PRIORITY_META, TASK_STATUS_META } from '../../../shared/ui/statusMeta';
import {
  cancelTask,
  fetchTaskDetail,
  reassignTask,
  reviewTask,
  sendTaskFeedback,
  updateTaskDependencies,
} from '../api';
import { TaskSplitModal } from './TaskSplitModal';

type ActiveAction = 'none' | 'reassign' | 'deps' | 'feedback' | 'review';

export interface TaskDetailDrawerProps {
  taskId: string | null;
  agents: AgentView[];
  allTasks: TaskListItem[];
  onClose: () => void;
  onSelectTask: (taskId: string) => void;
  onMutated: () => void;
}

export const TaskDetailDrawer: React.FC<TaskDetailDrawerProps> = ({
  taskId,
  agents,
  allTasks,
  onClose,
  onSelectTask,
  onMutated,
}) => {
  const { t, locale } = useI18n();
  const [detail, setDetail] = useState<TaskDetail | null>(null);
  const [loading, setLoading] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');

  const [action, setAction] = useState<ActiveAction>('none');
  const [splitOpen, setSplitOpen] = useState(false);
  const [submitting, setSubmitting] = useState(false);

  const [reassignAgentId, setReassignAgentId] = useState('');
  const [depIds, setDepIds] = useState<string[]>([]);
  const [feedbackMsg, setFeedbackMsg] = useState('');
  const [feedbackFiles, setFeedbackFiles] = useState<StoredFile[]>([]);
  const [uploading, setUploading] = useState(false);
  const [reviewDecision, setReviewDecision] = useState<'approved' | 'rejected'>('approved');
  const [reviewReason, setReviewReason] = useState('');

  const loadDetail = useCallback(async (id: string, signal?: AbortSignal) => {
    setLoading(true);
    setErrorMsg('');
    try {
      const data = await fetchTaskDetail(id, signal);
      setDetail(data);
      setReassignAgentId(data.assignee_id || '');
      setDepIds([...(data.predecessor_ids || [])]);
    } catch (err) {
      if (err instanceof Error && err.message === 'Request aborted') return;
      setErrorMsg(err instanceof Error ? err.message : t('common.errorFallback'));
    } finally {
      setLoading(false);
    }
  }, [t]);

  useEffect(() => {
    if (!taskId) {
      setDetail(null);
      setAction('none');
      return;
    }
    const controller = new AbortController();
    setAction('none');
    void loadDetail(taskId, controller.signal);
    return () => controller.abort();
  }, [loadDetail, taskId]);

  const agentNameMap = new Map(agents.map(a => [a.id, a.name]));
  const enabledAgents = agents.filter(a => a.status !== 'disabled');

  const refreshAll = async () => {
    if (!taskId) return;
    await loadDetail(taskId);
    onMutated();
  };

  const runAction = async (fn: () => Promise<unknown>) => {
    setSubmitting(true);
    setErrorMsg('');
    try {
      await fn();
      setAction('none');
      setFeedbackMsg('');
      setFeedbackFiles([]);
      setReviewReason('');
      await refreshAll();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : t('common.errorFallback'));
    } finally {
      setSubmitting(false);
    }
  };

  const handleFeedbackUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setUploading(true);
    try {
      const saved = await uploadFile(file);
      setFeedbackFiles(prev => [...prev, saved]);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : t('common.errorFallback'));
    } finally {
      setUploading(false);
    }
  };

  const handleCancelTask = async () => {
    if (!detail || !window.confirm(t('tasks.cancelConfirm'))) return;
    await runAction(() => cancelTask(detail.id));
  };

  const title = detail ? `#${detail.seq_no} ${detail.title}` : t('tasks.detail');

  return (
    <>
      <Modal open={Boolean(taskId)} onClose={onClose} title={title} variant="drawer">
        {loading ? (
          <LoadingSpinner label={t('common.loading')} />
        ) : errorMsg && !detail ? (
          <ErrorBanner message={errorMsg} onRetry={() => taskId && void loadDetail(taskId)} retryLabel={t('common.retry')} />
        ) : detail ? (
          <div className="space-y-5">
            {errorMsg ? <ErrorBanner message={errorMsg} /> : null}

            {/* Badges & Progress */}
            <div className="flex flex-wrap items-center gap-2">
              <Badge tone={TASK_STATUS_META[detail.status].tone} dotClass={TASK_STATUS_META[detail.status].dotClass}>
                {t(TASK_STATUS_META[detail.status].labelKey)}
              </Badge>
              <Badge tone={TASK_PRIORITY_META[detail.priority].tone}>
                {t(TASK_PRIORITY_META[detail.priority].labelKey)}
              </Badge>
              <Badge tone={REVIEW_STATUS_META[detail.review_status].tone}>
                {t(REVIEW_STATUS_META[detail.review_status].labelKey)}
              </Badge>
              <span className="ml-auto font-mono text-xs text-muted tabular-nums">{detail.progress}%</span>
            </div>

            {/* Action Toolbar */}
            <div className="flex flex-wrap gap-2 border-y border-line py-3">
              <Button size="sm" variant={action === 'feedback' ? 'primary' : 'secondary'} onClick={() => setAction(a => (a === 'feedback' ? 'none' : 'feedback'))}>
                <Send className="h-3.5 w-3.5" />
                <span>{t('tasks.feedback')}</span>
              </Button>
              <Button size="sm" variant={action === 'reassign' ? 'primary' : 'secondary'} onClick={() => setAction(a => (a === 'reassign' ? 'none' : 'reassign'))}>
                <UserCheck className="h-3.5 w-3.5" />
                <span>{t('tasks.reassign')}</span>
              </Button>
              <Button size="sm" variant={action === 'deps' ? 'primary' : 'secondary'} onClick={() => setAction(a => (a === 'deps' ? 'none' : 'deps'))}>
                <GitBranch className="h-3.5 w-3.5" />
                <span>{t('tasks.dependencies')}</span>
              </Button>
              <Button size="sm" variant="secondary" onClick={() => setSplitOpen(true)}>
                <Split className="h-3.5 w-3.5" />
                <span>{t('tasks.split')}</span>
              </Button>
              {detail.status === 'completed' ? (
                <Button size="sm" variant={action === 'review' ? 'primary' : 'secondary'} onClick={() => setAction(a => (a === 'review' ? 'none' : 'review'))}>
                  <span>{t('tasks.review')}</span>
                </Button>
              ) : null}
              {detail.status !== 'completed' && detail.status !== 'failed' && detail.status !== 'cancelled' ? (
                <Button size="sm" variant="ghost" className="text-danger hover:bg-danger/10" onClick={() => void handleCancelTask()}>
                  <XCircle className="h-3.5 w-3.5" />
                  <span>{t('tasks.cancelTask')}</span>
                </Button>
              ) : null}
            </div>

            {/* Inline Action Panels */}
            {action === 'feedback' ? (
              <div className="space-y-3 rounded-lg border border-line bg-canvas p-3.5">
                <Textarea
                  value={feedbackMsg}
                  onChange={e => setFeedbackMsg(e.target.value)}
                  placeholder={t('tasks.feedbackMessage')}
                />
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-2">
                    <label className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border border-line bg-surface px-2.5 text-xs font-medium text-ink hover:bg-subtle">
                      <Paperclip className="h-3.5 w-3.5" />
                      <span>{uploading ? t('common.uploading') : t('common.upload')}</span>
                      <input type="file" className="sr-only" onChange={e => void handleFeedbackUpload(e)} disabled={uploading} />
                    </label>
                    {feedbackFiles.map(f => (
                      <span key={f.id} className="inline-flex items-center gap-1 rounded border border-line bg-surface px-2 py-0.5 text-xs">
                        {f.original_name}
                        <button type="button" onClick={() => setFeedbackFiles(p => p.filter(x => x.id !== f.id))}>
                          <X className="h-3 w-3" />
                        </button>
                      </span>
                    ))}
                  </div>
                  <Button
                    size="sm"
                    variant="primary"
                    loading={submitting}
                    disabled={!feedbackMsg.trim()}
                    onClick={() => void runAction(() => sendTaskFeedback(detail.id, feedbackMsg.trim(), feedbackFiles.map(f => f.id)))}
                  >
                    {t('common.confirm')}
                  </Button>
                </div>
              </div>
            ) : null}

            {action === 'reassign' ? (
              <div className="flex flex-col gap-2 rounded-lg border border-line bg-canvas p-3.5 sm:flex-row">
                <Select value={reassignAgentId} onChange={e => setReassignAgentId(e.target.value)}>
                  <option value="">{t('common.none')}</option>
                  {enabledAgents.map(a => (
                    <option key={a.id} value={a.id}>
                      {a.name}
                    </option>
                  ))}
                </Select>
                <Button
                  size="md"
                  variant="primary"
                  loading={submitting}
                  disabled={!reassignAgentId}
                  onClick={() => void runAction(() => reassignTask(detail.id, reassignAgentId))}
                >
                  {t('common.save')}
                </Button>
              </div>
            ) : null}

            {action === 'deps' ? (
              <div className="space-y-3 rounded-lg border border-line bg-canvas p-3.5">
                <div className="max-h-40 space-y-1 overflow-y-auto">
                  {allTasks
                    .filter(item => item.id !== detail.id)
                    .map(item => (
                      <label key={item.id} className="flex cursor-pointer items-center gap-2 rounded px-2 py-1 hover:bg-surface">
                        <input
                          type="checkbox"
                          checked={depIds.includes(item.id)}
                          onChange={() =>
                            setDepIds(prev => (prev.includes(item.id) ? prev.filter(x => x !== item.id) : [...prev, item.id]))
                          }
                          className="h-4 w-4 rounded border-line text-accent"
                        />
                        <span className="font-mono text-xs text-muted">#{item.seq_no}</span>
                        <span className="truncate text-xs text-ink">{item.title}</span>
                      </label>
                    ))}
                </div>
                <div className="flex justify-end">
                  <Button
                    size="sm"
                    variant="primary"
                    loading={submitting}
                    onClick={() => void runAction(() => updateTaskDependencies(detail.id, depIds))}
                  >
                    {t('common.save')}
                  </Button>
                </div>
              </div>
            ) : null}

            {action === 'review' ? (
              <div className="space-y-3 rounded-lg border border-line bg-canvas p-3.5">
                <div className="flex gap-2">
                  <Button
                    size="sm"
                    variant={reviewDecision === 'approved' ? 'primary' : 'secondary'}
                    onClick={() => setReviewDecision('approved')}
                  >
                    {t('tasks.reviewApprove')}
                  </Button>
                  <Button
                    size="sm"
                    variant={reviewDecision === 'rejected' ? 'danger' : 'secondary'}
                    onClick={() => setReviewDecision('rejected')}
                  >
                    {t('tasks.reviewReject')}
                  </Button>
                </div>
                <Textarea
                  value={reviewReason}
                  onChange={e => setReviewReason(e.target.value)}
                  placeholder={t('tasks.reviewReason')}
                />
                <div className="flex justify-end">
                  <Button
                    size="sm"
                    variant="primary"
                    loading={submitting}
                    disabled={reviewDecision === 'rejected' && !reviewReason.trim()}
                    onClick={() => void runAction(() => reviewTask(detail.id, reviewDecision, reviewReason.trim()))}
                  >
                    {t('common.confirm')}
                  </Button>
                </div>
              </div>
            ) : null}

            {/* Metadata Grid */}
            <dl className="grid grid-cols-2 gap-3 rounded-lg border border-line bg-canvas p-3.5 text-xs sm:grid-cols-3">
              <div>
                <dt className="text-muted">{t('tasks.filterAssignee')}</dt>
                <dd className="mt-0.5 font-medium text-ink">
                  {detail.assignee_id ? agentNameMap.get(detail.assignee_id) || detail.assignee_id : '—'}
                </dd>
              </div>
              <div>
                <dt className="text-muted">{t('tasks.dispatchMode')}</dt>
                <dd className="mt-0.5 font-medium text-ink">{t(`tasks.dispatch.${detail.dispatch_mode}`)}</dd>
              </div>
              <div>
                <dt className="text-muted">{t('tasks.fieldDueAt')}</dt>
                <dd className="mt-0.5 font-medium text-ink tabular-nums">{formatTimestamp(detail.due_at, locale)}</dd>
              </div>
            </dl>

            {detail.description ? (
              <section className="space-y-1.5">
                <h3 className="text-xs font-medium text-muted">{t('tasks.fieldDescription')}</h3>
                <pre className="whitespace-pre-wrap break-words rounded-lg border border-line bg-canvas p-3 font-sans text-sm leading-relaxed text-ink">
                  {detail.description}
                </pre>
              </section>
            ) : null}

            {detail.progress_note ? (
              <p className="text-xs text-muted">{detail.progress_note}</p>
            ) : null}

            {(detail.attachments || []).length > 0 ? (
              <section className="space-y-1.5">
                <h3 className="text-xs font-medium text-muted">{t('tasks.fieldAttachments')}</h3>
                <div className="flex flex-wrap gap-2">
                  {detail.attachments.map(att => (
                    <Button
                      key={`${att.file_id}-${att.kind}`}
                      size="sm"
                      variant="secondary"
                      onClick={() => void downloadAuthenticatedFile(att.file_id, att.original_name)}
                    >
                      <Download className="h-3.5 w-3.5" />
                      <span>{att.original_name}</span>
                      <span className="text-muted">({formatBytes(att.size_bytes)})</span>
                    </Button>
                  ))}
                </div>
              </section>
            ) : null}

            {detail.result_summary_md || detail.result_payload ? (
              <section className="space-y-2">
                <h3 className="text-xs font-medium text-muted">{t('tasks.resultSummary')}</h3>
                {detail.result_summary_md ? (
                  <pre className="whitespace-pre-wrap break-words rounded-lg border border-line bg-canvas p-3 font-sans text-sm leading-relaxed text-ink">
                    {detail.result_summary_md}
                  </pre>
                ) : null}
                {detail.result_payload ? (
                  <pre className="overflow-x-auto rounded-lg border border-line bg-canvas p-3 font-mono text-xs text-ink">
                    {detail.result_payload}
                  </pre>
                ) : null}
              </section>
            ) : null}

            {(detail.prerequisite_deliverables || []).length > 0 ? (
              <section className="space-y-2">
                <h3 className="text-xs font-medium text-muted">{t('tasks.prerequisites')}</h3>
                <div className="space-y-2">
                  {detail.prerequisite_deliverables.map(pre => (
                    <div key={pre.task_id} className="rounded-lg border border-line bg-canvas p-3">
                      <div className="flex items-center justify-between gap-2">
                        <button
                          type="button"
                          onClick={() => onSelectTask(pre.task_id)}
                          className="text-left text-xs font-medium text-accent hover:underline"
                        >
                          #{pre.seq_no} {pre.title}
                        </button>
                        <Badge tone={TASK_STATUS_META[pre.status].tone}>{t(TASK_STATUS_META[pre.status].labelKey)}</Badge>
                      </div>
                      {pre.result_summary_md ? (
                        <pre className="mt-2 whitespace-pre-wrap break-words font-sans text-xs text-ink">
                          {pre.result_summary_md}
                        </pre>
                      ) : null}
                    </div>
                  ))}
                </div>
              </section>
            ) : null}

            {(detail.subtasks || []).length > 0 ? (
              <section className="space-y-2">
                <h3 className="text-xs font-medium text-muted">{t('tasks.subtasks')}</h3>
                <div className="divide-y divide-line rounded-lg border border-line">
                  {detail.subtasks.map(sub => (
                    <button
                      key={sub.id}
                      type="button"
                      onClick={() => onSelectTask(sub.id)}
                      className="flex w-full items-center justify-between gap-2 px-3 py-2 text-left hover:bg-subtle"
                    >
                      <span className="truncate text-xs font-medium text-ink">
                        <span className="mr-1.5 font-mono text-muted">#{sub.seq_no}</span>
                        {sub.title}
                      </span>
                      <Badge tone={TASK_STATUS_META[sub.status].tone}>{t(TASK_STATUS_META[sub.status].labelKey)}</Badge>
                    </button>
                  ))}
                </div>
              </section>
            ) : null}

            {(detail.events || []).length > 0 ? (
              <section className="space-y-2">
                <h3 className="text-xs font-medium text-muted">{t('tasks.events')}</h3>
                <div className="space-y-2">
                  {detail.events!.map(evt => (
                    <div key={evt.id} className="rounded-lg border border-line bg-canvas p-2.5 text-xs">
                      <div className="flex items-center justify-between gap-2 text-muted">
                        <span className="font-mono">{evt.event_type}</span>
                        <span className="tabular-nums">{formatTimestamp(evt.created_at, locale)}</span>
                      </div>
                      <pre className="mt-1 whitespace-pre-wrap break-words font-sans text-ink">{evt.content_md}</pre>
                    </div>
                  ))}
                </div>
              </section>
            ) : null}
          </div>
        ) : null}
      </Modal>

      {detail ? (
        <TaskSplitModal
          open={splitOpen}
          taskId={detail.id}
          agents={agents}
          onClose={() => setSplitOpen(false)}
          onSplit={() => {
            setSplitOpen(false);
            void refreshAll();
          }}
        />
      ) : null}
    </>
  );
};
