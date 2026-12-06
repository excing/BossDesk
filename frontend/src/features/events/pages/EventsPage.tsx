import React, { useCallback, useEffect, useState } from 'react';
import { CheckCheck, Download, ExternalLink, RefreshCw } from 'lucide-react';
import { useI18n } from '../../../app/providers/I18nProvider';
import type { InboxEvent } from '../../../shared/contract/types';
import { formatBytes, formatTimestamp } from '../../../shared/format/date';
import { downloadAuthenticatedFile } from '../../../shared/http/client';
import { Badge } from '../../../shared/ui/Badge';
import { Button, EmptyState, ErrorBanner, Input, LoadingSpinner } from '../../../shared/ui/Controls';
import { ackEvents, fetchEvents } from '../api';

export interface EventsPageProps {
  onOpenTask?: (taskId: string) => void;
}

const EventsPage: React.FC<EventsPageProps> = ({ onOpenTask }) => {
  const { t, locale } = useI18n();
  const [events, setEvents] = useState<InboxEvent[]>([]);
  const [unreadOnly, setUnreadOnly] = useState(true);
  const [taskFilter, setTaskFilter] = useState('');
  const [loading, setLoading] = useState(true);
  const [errorMsg, setErrorMsg] = useState('');

  const load = useCallback(async (signal?: AbortSignal) => {
    setLoading(true);
    setErrorMsg('');
    try {
      const data = await fetchEvents({ unreadOnly, taskId: taskFilter }, signal);
      setEvents(data || []);
    } catch (err) {
      if (err instanceof Error && err.message === 'Request aborted') return;
      setErrorMsg(err instanceof Error ? err.message : t('common.errorFallback'));
    } finally {
      setLoading(false);
    }
  }, [t, taskFilter, unreadOnly]);

  useEffect(() => {
    const controller = new AbortController();
    void load(controller.signal);
    return () => controller.abort();
  }, [load]);

  const handleAck = async (ids: string[]) => {
    if (ids.length === 0) return;
    try {
      await ackEvents(ids);
      await load();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : t('common.errorFallback'));
    }
  };

  const unreadIds = events.filter(e => !e.is_read).map(e => e.id);

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-xl font-semibold tracking-tight text-ink">{t('events.title')}</h1>
        <div className="flex flex-wrap items-center gap-2">
          <Button size="sm" variant="secondary" onClick={() => void load()}>
            <RefreshCw className="h-3.5 w-3.5" />
            <span>{t('common.refresh')}</span>
          </Button>
          {unreadIds.length > 0 ? (
            <Button size="sm" variant="primary" onClick={() => void handleAck(unreadIds)}>
              <CheckCheck className="h-3.5 w-3.5" />
              <span>{t('events.markAllVisibleRead')}</span>
            </Button>
          ) : null}
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-3 rounded-xl border border-line bg-surface p-3">
        <label className="flex cursor-pointer items-center gap-2 text-sm text-ink">
          <input
            type="checkbox"
            checked={unreadOnly}
            onChange={e => setUnreadOnly(e.target.checked)}
            className="h-4 w-4 rounded border-line text-accent focus:ring-accent"
          />
          <span>{t('events.unreadOnly')}</span>
        </label>
        <div className="w-full sm:w-64">
          <Input
            value={taskFilter}
            onChange={e => setTaskFilter(e.target.value)}
            placeholder={t('events.taskIdPlaceholder')}
          />
        </div>
      </div>

      {errorMsg ? <ErrorBanner message={errorMsg} onRetry={() => void load()} retryLabel={t('common.retry')} /> : null}

      {loading ? (
        <LoadingSpinner label={t('common.loading')} />
      ) : events.length === 0 ? (
        <EmptyState title={t('common.empty')} />
      ) : (
        <div className="space-y-2.5">
          {events.map(evt => (
            <article key={evt.id} className="rounded-xl border border-line bg-surface p-4">
              <div className="flex flex-wrap items-start justify-between gap-2">
                <div className="flex flex-wrap items-center gap-2">
                  <Badge tone={evt.is_read ? 'neutral' : 'accent'}>
                    {evt.is_read ? t('events.readBadge') : t('events.unreadBadge')}
                  </Badge>
                  <span className="font-mono text-xs font-medium text-ink">{evt.event_type}</span>
                  <span className="text-xs text-muted">
                    {t('events.sender')}: {evt.sender_id}
                  </span>
                </div>
                <div className="flex items-center gap-2">
                  <span className="text-xs text-muted tabular-nums">{formatTimestamp(evt.created_at, locale)}</span>
                  {evt.task_id && onOpenTask ? (
                    <Button size="sm" variant="ghost" onClick={() => onOpenTask(evt.task_id!)}>
                      <ExternalLink className="h-3.5 w-3.5" />
                    </Button>
                  ) : null}
                  {!evt.is_read ? (
                    <Button size="sm" variant="secondary" onClick={() => void handleAck([evt.id])}>
                      {t('events.markRead')}
                    </Button>
                  ) : null}
                </div>
              </div>

              <pre className="mt-2.5 whitespace-pre-wrap break-words font-sans text-sm leading-relaxed text-ink">
                {evt.content_md}
              </pre>

              {(evt.attachments || []).length > 0 ? (
                <div className="mt-3 flex flex-wrap gap-2">
                  {evt.attachments.map(att => (
                    <Button
                      key={att.file_id}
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
              ) : null}
            </article>
          ))}
        </div>
      )}
    </div>
  );
};

export default EventsPage;
