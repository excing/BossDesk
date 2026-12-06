export type Locale = 'zh-CN' | 'en-US';

const LOCALE_STORAGE_KEY = 'bossdesk.locale.v1';

export const normalizeLocale = (raw: string | null | undefined): Locale => {
  if (!raw) return 'zh-CN';
  const lower = raw.toLowerCase();
  return lower.startsWith('en') ? 'en-US' : 'zh-CN';
};

export const detectInitialLocale = (): Locale => {
  if (typeof window === 'undefined') return 'zh-CN';
  try {
    const saved = window.localStorage.getItem(LOCALE_STORAGE_KEY);
    if (saved === 'zh-CN' || saved === 'en-US') return saved;
  } catch {
    // Ignore storage access errors in restricted contexts.
  }
  return normalizeLocale(typeof navigator !== 'undefined' ? navigator.language : 'zh-CN');
};

export const persistLocale = (locale: Locale): void => {
  if (typeof document !== 'undefined') {
    document.documentElement.lang = locale;
  }
  if (typeof window === 'undefined') return;
  try {
    window.localStorage.setItem(LOCALE_STORAGE_KEY, locale);
  } catch {
    // Ignore storage access errors.
  }
};

export const getActiveLocale = (): Locale => {
  if (typeof document !== 'undefined' && (document.documentElement.lang === 'en-US' || document.documentElement.lang === 'zh-CN')) {
    return document.documentElement.lang;
  }
  return detectInitialLocale();
};

export const toAcceptLanguage = (locale: Locale): string => (locale === 'en-US' ? 'en-US,en;q=0.9' : 'zh-CN,zh;q=0.9');
