import React, { useCallback, useEffect, useState } from 'react';
import { Plus, RefreshCw } from 'lucide-react';
import { useI18n } from '../../../app/providers/I18nProvider';
import type { AgentView, TaskListItem, TaskStatus } from '../../../shared/contract/types';
import { formatTimestamp } from '../../../shared/format/date';
import { Badge } from '../../../shared/ui/Badge';
import { Button, EmptyState, ErrorBanner, LoadingSpinner, Select } from '../../../shared/ui/Controls';
import { TASK_PRIORITY_META, TASK_STATUS_META } from '../../../shared/ui/statusMeta';
import { fetchTaskAgentOptions, fetchTasks } from '../api';
import { TaskCreateModal } from '../components/TaskCreateModal';
import { TaskDetailDrawer } from '../components/TaskDetailDrawer';

const ALL_STATUSES: TaskStatus[] = [
  'blocked',
  'ready',
  'in_progress',
  'reopened',
  'completed',
  'failed',
  'cancelled',
];

export interface TasksPageProps {
  initialTaskId?: string;
}

const TasksPage: React.FC<TasksPageProps> = ({ initialTaskId }) => {
  const { t, locale } = useI18n();
  const [tasks, setTasks] = useState<TaskListItem[]>([]);
  const [agents, setAgents] = useState<AgentView[]>([]);
  const [loading, setLoading] = useState(true);
  const [errorMsg, setErrorMsg] = useState('');

  const [statusFilter, setStatusFilter] = useState('');
  const [assigneeFilter, setAssigneeFilter] = useState('');
  const [unreadOnly, setUnreadOnly] = useState(false);
  const [sortBy, setSortBy] = useState<'created_at' | 'priority' | 'due_at'>('created_at');

  const [createOpen, setCreateOpen] = useState(false);
  const [activeTaskId, setActiveTaskId] = useState<string | null>(initialTaskId || null);

  useEffect(() => {
    if (initialTaskId) {
      setActiveTaskId(initialTaskId);
    }
  }, [initialTaskId]);

  const load = useCallback(async (signal?: AbortSignal) => {
    setLoading(true);
    setErrorMsg('');
    try {
      const [taskList, agentList] = await Promise.all([
        fetchTasks(
          {
            status: statusFilter || undefined,
            assignee_id: assigneeFilter || undefined,
            has_unread_events: unreadOnly,
            sort_by: sortBy,
          },
          signal,
        ),
        fetchTaskAgentOptions(signal),
      ]);
      setTasks(taskList || []);
      setAgents(agentList || []);
    } catch (err) {
      if (err instanceof Error && err.message === 'Request aborted') return;
      setErrorMsg(err instanceof Error ? err.message : t('common.errorFallback'));
    } finally {
      setLoading(false);
    }
  }, [assigneeFilter, sortBy, statusFilter, t, unreadOnly]);

  useEffect(() => {
    const controller = new AbortController();
    void load(controller.signal);
    return () => controller.abort();
  }, [load]);

  const agentNameMap = new Map(agents.map(a => [a.id, a.name]));

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-xl font-semibold tracking-tight text-ink">{t('tasks.title')}</h1>
        <div className="flex items-center gap-2">
          <Button size="sm" variant="secondary" onClick={() => void load()}>
            <RefreshCw className="h-3.5 w-3.5" />
            <span>{t('common.refresh')}</span>
          </Button>
          <Button size="sm" variant="primary" onClick={() => setCreateOpen(true)}>
            <Plus className="h-4 w-4" />
            <span>{t('tasks.create')}</span>
          </Button>
        </div>
      </div>

      {/* Filter Bar */}
      <div className="grid gap-2.5 rounded-xl border border-line bg-surface p-3 sm:grid-cols-2 lg:grid-cols-4">
        <Select value={statusFilter} onChange={e => setStatusFilter(e.target.value)} aria-label={t('tasks.filterStatus')}>
          <option value="">{t('tasks.filterStatus')}: {t('common.all')}</option>
          {ALL_STATUSES.map(s => (
            <option key={s} value={s}>
              {t(TASK_STATUS_META[s].labelKey)}
            </option>
          ))}
        </Select>

        <Select value={assigneeFilter} onChange={e => setAssigneeFilter(e.target.value)} aria-label={t('tasks.filterAssignee')}>
          <option value="">{t('tasks.filterAssignee')}: {t('common.all')}</option>
          {agents.map(a => (
            <option key={a.id} value={a.id}>
              {a.name}
            </option>
          ))}
        </Select>

        <Select
          value={sortBy}
          onChange={e => setSortBy(e.target.value as 'created_at' | 'priority' | 'due_at')}
          aria-label={t('tasks.sortBy')}
        >
          <option value="created_at">{t('tasks.sortBy')}: {t('tasks.sortCreated')}</option>
          <option value="priority">{t('tasks.sortBy')}: {t('tasks.sortPriority')}</option>
          <option value="due_at">{t('tasks.sortBy')}: {t('tasks.sortDue')}</option>
        </Select>

        <label className="flex h-9 cursor-pointer items-center gap-2 rounded-lg border border-line px-3 text-sm text-ink">
          <input
            type="checkbox"
            checked={unreadOnly}
            onChange={e => setUnreadOnly(e.target.checked)}
            className="h-4 w-4 rounded border-line text-accent focus:ring-accent"
          />
          <span>{t('tasks.filterUnread')}</span>
        </label>
      </div>

      {errorMsg ? <ErrorBanner message={errorMsg} onRetry={() => void load()} retryLabel={t('common.retry')} /> : null}

      {loading ? (
        <LoadingSpinner label={t('common.loading')} />
      ) : tasks.length === 0 ? (
        <EmptyState title={t('common.empty')} />
      ) : (
        <>
          {/* Desktop & Tablet Table */}
          <div className="hidden overflow-x-auto rounded-xl border border-line bg-surface md:block">
            <table className="w-full border-collapse text-left text-sm">
              <thead>
                <tr className="border-b border-line text-xs font-medium text-muted">
                  <th className="w-20 px-4 py-3">{t('tasks.seq')}</th>
                  <th className="px-4 py-3">{t('tasks.fieldTitle')}</th>
                  <th className="px-4 py-3">{t('common.status')}</th>
                  <th className="px-4 py-3">{t('tasks.fieldPriority')}</th>
                  <th className="px-4 py-3">{t('tasks.filterAssignee')}</th>
                  <th className="w-20 px-4 py-3 text-right">{t('tasks.progress')}</th>
                  <th className="px-4 py-3 text-right">{t('common.updatedAt')}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {tasks.map(task => {
                  const statusMeta = TASK_STATUS_META[task.status];
                  const priorityMeta = TASK_PRIORITY_META[task.priority];
                  return (
                    <tr
                      key={task.id}
                      onClick={() => setActiveTaskId(task.id)}
                      className="cursor-pointer hover:bg-subtle/60"
                    >
                      <td className="px-4 py-3 font-mono text-xs text-muted tabular-nums">#{task.seq_no}</td>
                      <td className="max-w-sm px-4 py-3">
                        <div className="flex items-center gap-2">
                          <span className="truncate font-medium text-ink">{task.title}</span>
                          {task.unread_event_count > 0 ? (
                            <Badge tone="accent" className="tabular-nums">
                              {task.unread_event_count}
                            </Badge>
                          ) : null}
                          {task.subtask_summary && task.subtask_summary.total > 0 ? (
                            <span className="font-mono text-xs text-muted tabular-nums">
                              {task.subtask_summary.completed}/{task.subtask_summary.total}
                            </span>
                          ) : null}
                        </div>
                      </td>
                      <td className="px-4 py-3">
                        <Badge tone={statusMeta.tone} dotClass={statusMeta.dotClass}>
                          {t(statusMeta.labelKey)}
                        </Badge>
                      </td>
                      <td className="px-4 py-3">
                        <Badge tone={priorityMeta.tone}>{t(priorityMeta.labelKey)}</Badge>
                      </td>
                      <td className="px-4 py-3 text-xs text-ink">
                        {task.assignee_id ? agentNameMap.get(task.assignee_id) || task.assignee_id : '—'}
                      </td>
                      <td className="px-4 py-3 text-right font-mono text-xs text-muted tabular-nums">
                        {task.progress}%
                      </td>
                      <td className="px-4 py-3 text-right text-xs text-muted tabular-nums">
                        {formatTimestamp(task.updated_at, locale)}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>

          {/* Mobile Card List */}
          <div className="space-y-2.5 md:hidden">
            {tasks.map(task => {
              const statusMeta = TASK_STATUS_META[task.status];
              const priorityMeta = TASK_PRIORITY_META[task.priority];
              return (
                <article
                  key={task.id}
                  onClick={() => setActiveTaskId(task.id)}
                  className="cursor-pointer space-y-2.5 rounded-xl border border-line bg-surface p-3.5 active:bg-subtle"
                >
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span className="font-mono text-xs text-muted tabular-nums">#{task.seq_no}</span>
                        <h2 className="truncate text-sm font-semibold text-ink">{task.title}</h2>
                      </div>
                    </div>
                    {task.unread_event_count > 0 ? (
                      <Badge tone="accent" className="tabular-nums">
                        {task.unread_event_count}
                      </Badge>
                    ) : null}
                  </div>
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-1.5">
                      <Badge tone={statusMeta.tone} dotClass={statusMeta.dotClass}>
                        {t(statusMeta.labelKey)}
                      </Badge>
                      <Badge tone={priorityMeta.tone}>{t(priorityMeta.labelKey)}</Badge>
                    </div>
                    <span className="text-xs text-muted">
                      {task.assignee_id ? agentNameMap.get(task.assignee_id) || task.assignee_id : '—'} · {task.progress}%
                    </span>
                  </div>
                </article>
              );
            })}
          </div>
        </>
      )}

      <TaskCreateModal
        open={createOpen}
        agents={agents}
        existingTasks={tasks}
        onClose={() => setCreateOpen(false)}
        onCreated={id => {
          setCreateOpen(false);
          setActiveTaskId(id);
          void load();
        }}
      />

      <TaskDetailDrawer
        taskId={activeTaskId}
        agents={agents}
        allTasks={tasks}
        onClose={() => setActiveTaskId(null)}
        onSelectTask={id => setActiveTaskId(id)}
        onMutated={() => void load()}
      />
    </div>
  );
};

export default TasksPage;
