import React, { useState } from 'react';
import { Globe, Moon, Sun, Monitor } from 'lucide-react';
import { useI18n } from '../../../app/providers/I18nProvider';
import { useSession } from '../../../app/providers/SessionProvider';
import { useTheme } from '../../../app/providers/ThemeProvider';
import { Button, Field, Input } from '../../../shared/ui/Controls';

export const SessionGate: React.FC = () => {
  const { checkingAuth, signIn } = useSession();
  const { t, locale, toggleLocale } = useI18n();
  const { preference, cyclePreference } = useTheme();

  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');

  if (checkingAuth) {
    return (
      <main className="flex min-h-screen items-center justify-center bg-canvas" aria-label={t('common.loading')}>
        <div className="h-5 w-5 animate-spin rounded-full border-2 border-line border-t-accent" />
      </main>
    );
  }

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrorMsg('');
    setSubmitting(true);
    try {
      await signIn(username.trim(), password);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : t('common.errorFallback'));
    } finally {
      setSubmitting(false);
    }
  };

  const ThemeIcon = preference === 'dark' ? Moon : preference === 'light' ? Sun : Monitor;

  return (
    <main className="relative flex min-h-screen flex-col items-center justify-center bg-canvas p-4">
      <div className="absolute right-4 top-4 flex items-center gap-1.5">
        <Button size="sm" variant="ghost" onClick={cyclePreference} aria-label={t(`theme.${preference}`)}>
          <ThemeIcon className="h-4 w-4" />
        </Button>
        <Button size="sm" variant="ghost" onClick={toggleLocale}>
          <Globe className="h-4 w-4" />
          <span>{locale === 'zh-CN' ? t('locale.en') : t('locale.zh')}</span>
        </Button>
      </div>

      <section className="w-full max-w-sm rounded-xl border border-line bg-surface p-6 shadow-sm">
        <div className="mb-6 flex items-center gap-2.5">
          <img src="/static/favicon.svg" alt="" className="h-7 w-7 rounded-md" />
          <h1 className="text-lg font-semibold tracking-tight text-ink">{t('auth.title')}</h1>
        </div>

        <form className="space-y-4" onSubmit={handleSubmit}>
          <Field label={t('auth.username')}>
            <Input
              autoFocus
              autoComplete="username"
              value={username}
              onChange={e => setUsername(e.target.value)}
              required
            />
          </Field>

          <Field label={t('auth.password')}>
            <Input
              type="password"
              autoComplete="current-password"
              value={password}
              onChange={e => setPassword(e.target.value)}
              required
            />
          </Field>

          {errorMsg ? (
            <p role="alert" className="rounded-lg border border-danger/30 bg-danger/10 px-3 py-2 text-xs text-danger">
              {errorMsg}
            </p>
          ) : null}

          <Button type="submit" variant="primary" loading={submitting} className="w-full">
            {submitting ? t('auth.loggingIn') : t('auth.login')}
          </Button>
        </form>
      </section>
    </main>
  );
};
