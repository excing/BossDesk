import type { Locale } from '../i18n/locale';

export const formatTimestamp = (ms: number | null | undefined, locale: Locale): string => {
  if (!ms) return '—';
  try {
    return new Intl.DateTimeFormat(locale, {
      month: 'short',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
    }).format(new Date(ms));
  } catch {
    return new Date(ms).toISOString();
  }
};

export const formatBytes = (bytes: number): string => {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
};

export const toDateTimeLocalInput = (ms: number | null | undefined): string => {
  if (!ms) return '';
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
};

export const fromDateTimeLocalInput = (val: string): number | null => {
  if (!val.trim()) return null;
  const ts = new Date(val).getTime();
  return Number.isFinite(ts) ? ts : null;
};
