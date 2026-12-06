export interface ApiErrorPayload {
  code: string;
  message: string;
  detail?: string;
  details?: unknown;
}

export interface ApiEnvelope<T> {
  ok: boolean;
  data?: T;
  error?: ApiErrorPayload;
}

export interface LoginResult {
  token: string;
  expires_at: number;
  username: string;
}

export interface AdminMe {
  actor_id: string;
  is_admin: boolean;
}

export interface PermissionView {
  code: string;
  name: string;
  description: string;
}

export interface Role {
  id: string;
  code: string;
  name: string;
  description: string;
  is_system: boolean;
  permissions: string[];
  created_at: number;
  updated_at: number;
}

export interface Team {
  id: string;
  name: string;
  description: string;
  member_ids: string[];
  created_at: number;
  updated_at: number;
}

export type AgentStatus = 'pending_activation' | 'active' | 'disabled';

export interface AgentView {
  id: string;
  name: string;
  capability_desc: string;
  status: AgentStatus;
  api_key_prefix: string;
  has_pending_init: boolean;
  activated_at: number | null;
  last_seen_at: number | null;
  webhook_url: string | null;
  has_webhook_secret: boolean;
  role_ids: string[];
  member_team_ids: string[];
  managed_team_ids: string[];
  created_at: number;
  updated_at: number;
}

export interface AgentCreatedView {
  agent: AgentView;
  init_url: string;
}

export type TaskStatus =
  | 'blocked'
  | 'ready'
  | 'in_progress'
  | 'reopened'
  | 'completed'
  | 'failed'
  | 'cancelled';

export type TaskPriority = 'low' | 'medium' | 'high' | 'urgent';

export type ReviewStatus = 'pending' | 'approved' | 'rejected' | 'reopened';

export type DispatchMode = 'manual' | 'jev' | 'default_fallback';

export interface TaskAttachment {
  file_id: string;
  kind: 'context' | 'deliverable' | string;
  original_name: string;
  mime_type: string;
  size_bytes: number;
}

export interface SubtaskSummary {
  total: number;
  blocked: number;
  ready: number;
  in_progress: number;
  reopened: number;
  completed: number;
  failed: number;
  cancelled: number;
  all_terminal: boolean;
}

export interface Task {
  id: string;
  seq_no: number;
  root_task_id: string | null;
  parent_task_id: string | null;
  title: string;
  description: string;
  priority: TaskPriority;
  status: TaskStatus;
  review_status: ReviewStatus;
  review_reason: string;
  reviewer_id: string | null;
  reviewed_at: number | null;
  progress: number;
  progress_note: string;
  creator_id: string;
  assigner_id: string;
  assignee_id: string | null;
  dispatch_mode: DispatchMode;
  due_at: number | null;
  started_at: number | null;
  completed_at: number | null;
  result_summary_md: string | null;
  result_status_note: string | null;
  result_payload: string | null;
  created_at: number;
  updated_at: number;
}

export interface TaskListItem extends Task {
  subtask_summary?: SubtaskSummary;
  unread_event_count: number;
}

export interface PrerequisiteDeliverable {
  task_id: string;
  seq_no: number;
  title: string;
  status: TaskStatus;
  assignee_id: string | null;
  result_summary_md: string | null;
  result_status_note: string | null;
  result_payload: string | null;
  deliverables: TaskAttachment[];
  completed_at: number | null;
}

export interface EventAttachment {
  file_id: string;
  original_name: string;
  mime_type: string;
  size_bytes: number;
}

export interface EventRecord {
  id: string;
  task_id: string | null;
  event_type: string;
  sender_id: string;
  content_md: string;
  attachments: EventAttachment[];
  created_at: number;
}

export interface InboxEvent extends EventRecord {
  recipient_id: string;
  is_read: boolean;
  read_at: number | null;
  webhook_status: string;
}

export interface TaskDetail extends Task {
  attachments: TaskAttachment[];
  predecessor_ids: string[];
  prerequisite_deliverables: PrerequisiteDeliverable[];
  subtasks: Task[];
  subtask_summary?: SubtaskSummary;
  unread_events?: InboxEvent[];
  events?: EventRecord[];
}

export interface ReviewResult {
  reviewed_task: Task;
  reopened_downstream: Task[];
  reopened_ancestors: Task[];
}

export interface CancelRejectedItem {
  task_id: string;
  seq_no: number;
  title: string;
  status: TaskStatus;
  reason: string;
}

export interface CancelResult {
  cancelled_tasks: Task[];
  rejected_tasks: CancelRejectedItem[];
}

export interface StoredFile {
  id: string;
  storage_key: string;
  original_name: string;
  mime_type: string;
  size_bytes: number;
  sha256: string;
  uploader_id: string;
  created_at: number;
}

export interface SettingsView {
  default_agent_id: string | null;
  jev_enabled: boolean;
  jev_base_url: string;
  jev_model: string;
  has_jev_api_key: boolean;
  jev_api_key_mask?: string;
  public_base_url: string;
  updated_at: number;
}

export interface UpdateSettingsCommand {
  default_agent_id: string | null;
  jev_enabled: boolean;
  jev_base_url: string;
  jev_api_key: string | null;
  jev_model: string;
  public_base_url: string;
}
