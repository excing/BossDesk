import type { AgentStatus, ReviewStatus, TaskPriority, TaskStatus } from '../contract/types';
import type { MessageKey } from '../i18n/messages';

export type Tone = 'neutral' | 'accent' | 'success' | 'warning' | 'danger';

export const TASK_STATUS_META: Record<TaskStatus, { labelKey: MessageKey; tone: Tone; dotClass: string }> = {
  blocked: { labelKey: 'tasks.status.blocked', tone: 'neutral', dotClass: 'bg-muted' },
  ready: { labelKey: 'tasks.status.ready', tone: 'accent', dotClass: 'bg-accent' },
  in_progress: { labelKey: 'tasks.status.in_progress', tone: 'warning', dotClass: 'bg-warning' },
  reopened: { labelKey: 'tasks.status.reopened', tone: 'warning', dotClass: 'bg-warning' },
  completed: { labelKey: 'tasks.status.completed', tone: 'success', dotClass: 'bg-success' },
  failed: { labelKey: 'tasks.status.failed', tone: 'danger', dotClass: 'bg-danger' },
  cancelled: { labelKey: 'tasks.status.cancelled', tone: 'neutral', dotClass: 'bg-muted/60' },
};

export const TASK_PRIORITY_META: Record<TaskPriority, { labelKey: MessageKey; tone: Tone }> = {
  low: { labelKey: 'tasks.priority.low', tone: 'neutral' },
  medium: { labelKey: 'tasks.priority.medium', tone: 'accent' },
  high: { labelKey: 'tasks.priority.high', tone: 'warning' },
  urgent: { labelKey: 'tasks.priority.urgent', tone: 'danger' },
};

export const REVIEW_STATUS_META: Record<ReviewStatus, { labelKey: MessageKey; tone: Tone }> = {
  pending: { labelKey: 'tasks.reviewStatus.pending', tone: 'neutral' },
  approved: { labelKey: 'tasks.reviewStatus.approved', tone: 'success' },
  rejected: { labelKey: 'tasks.reviewStatus.rejected', tone: 'danger' },
  reopened: { labelKey: 'tasks.reviewStatus.reopened', tone: 'warning' },
};

export const AGENT_STATUS_META: Record<AgentStatus, { labelKey: MessageKey; tone: Tone; dotClass: string }> = {
  pending_activation: { labelKey: 'agents.status.pending_activation', tone: 'warning', dotClass: 'bg-warning' },
  active: { labelKey: 'agents.status.active', tone: 'success', dotClass: 'bg-success' },
  disabled: { labelKey: 'agents.status.disabled', tone: 'neutral', dotClass: 'bg-muted' },
};
