import type {
  AgentView,
  CancelResult,
  ReviewResult,
  TaskDetail,
  TaskListItem,
  TaskPriority,
} from '../../shared/contract/types';
import { http } from '../../shared/http/client';

export interface TaskFilterParams {
  status?: string;
  assignee_id?: string;
  has_unread_events?: boolean;
  sort_by?: 'created_at' | 'priority' | 'due_at';
  limit?: number;
  offset?: number;
}

export interface CreateTaskPayload {
  title: string;
  description: string;
  priority: TaskPriority;
  assignee_id: string | null;
  due_at: number | null;
  predecessor_task_ids: string[];
  context_file_ids: string[];
}

export interface SplitSubtaskPayload {
  title: string;
  description: string;
  priority: TaskPriority;
  assignee_id: string;
  due_at: number | null;
  predecessor_task_ids: string[];
  predecessor_step_indices: number[];
  context_file_ids: string[];
}

export const fetchTasks = (filter: TaskFilterParams, signal?: AbortSignal): Promise<TaskListItem[]> =>
  http.get<TaskListItem[]>(
    '/api/v1/admin/tasks',
    {
      status: filter.status || undefined,
      assignee_id: filter.assignee_id || undefined,
      has_unread_events: filter.has_unread_events ? 'true' : undefined,
      sort_by: filter.sort_by || undefined,
      limit: filter.limit ?? 100,
      offset: filter.offset ?? 0,
    },
    { signal },
  );

export const fetchTaskDetail = (id: string, signal?: AbortSignal): Promise<TaskDetail> =>
  http.get<TaskDetail>(`/api/v1/admin/tasks/${encodeURIComponent(id)}`, undefined, { signal });

export const fetchTaskAgentOptions = (signal?: AbortSignal): Promise<AgentView[]> =>
  http.get<AgentView[]>('/api/v1/admin/agents', undefined, { signal });

export const createTask = (payload: CreateTaskPayload): Promise<TaskDetail> =>
  http.post<TaskDetail>('/api/v1/admin/tasks', payload);

export const splitTask = (id: string, subtasks: SplitSubtaskPayload[]): Promise<TaskDetail[]> =>
  http.post<TaskDetail[]>(`/api/v1/admin/tasks/${encodeURIComponent(id)}/split`, { subtasks });

export const sendTaskFeedback = (id: string, message: string, fileIds: string[]): Promise<TaskDetail> =>
  http.post<TaskDetail>(`/api/v1/admin/tasks/${encodeURIComponent(id)}/feedback`, {
    message,
    file_ids: fileIds,
  });

export const reassignTask = (id: string, assigneeId: string): Promise<TaskDetail> =>
  http.patch<TaskDetail>(`/api/v1/admin/tasks/${encodeURIComponent(id)}/reassign`, {
    assignee_id: assigneeId,
  });

export const updateTaskDependencies = (id: string, predecessorIds: string[]): Promise<TaskDetail> =>
  http.put<TaskDetail>(`/api/v1/admin/tasks/${encodeURIComponent(id)}/dependencies`, {
    predecessor_task_ids: predecessorIds,
  });

export const reviewTask = (id: string, decision: 'approved' | 'rejected', reason: string): Promise<ReviewResult> =>
  http.post<ReviewResult>(`/api/v1/admin/tasks/${encodeURIComponent(id)}/review`, { decision, reason });

export const cancelTask = (id: string): Promise<CancelResult> =>
  http.post<CancelResult>(`/api/v1/admin/tasks/${encodeURIComponent(id)}/cancel`, {});
