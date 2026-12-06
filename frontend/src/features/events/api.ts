import type { InboxEvent } from '../../shared/contract/types';
import { http } from '../../shared/http/client';

export const fetchEvents = (
  params: { unreadOnly: boolean; taskId?: string; limit?: number; offset?: number },
  signal?: AbortSignal,
): Promise<InboxEvent[]> =>
  http.get<InboxEvent[]>(
    '/api/v1/admin/events',
    {
      unread_only: params.unreadOnly,
      task_id: params.taskId?.trim() || undefined,
      limit: params.limit ?? 50,
      offset: params.offset ?? 0,
    },
    { signal },
  );

export const ackEvents = (eventIds: string[]): Promise<{ marked_read: number }> =>
  http.post<{ marked_read: number }>('/api/v1/admin/events/ack', { event_ids: eventIds });
