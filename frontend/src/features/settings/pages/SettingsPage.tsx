import React, { useCallback, useEffect, useState } from 'react';
import type { AgentView, SettingsView } from '../../../shared/contract/types';
import { Button, ErrorBanner, Field, Input, LoadingSpinner, Select } from '../../../shared/ui/Controls';
import { useI18n } from '../../../app/providers/I18nProvider';
import { fetchAgentOptions, fetchSettings, saveSettings } from '../api';

const SettingsPage: React.FC = () => {
  const { t } = useI18n();
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');
  const [savedNotice, setSavedNotice] = useState(false);

  const [agents, setAgents] = useState<AgentView[]>([]);
  const [view, setView] = useState<SettingsView | null>(null);
  const [publicBaseURL, setPublicBaseURL] = useState('');
  const [defaultAgentID, setDefaultAgentID] = useState('');
  const [jevEnabled, setJevEnabled] = useState(false);
  const [jevBaseURL, setJevBaseURL] = useState('');
  const [jevModel, setJevModel] = useState('');
  const [jevAPIKeyInput, setJevAPIKeyInput] = useState('');

  const load = useCallback(async (signal?: AbortSignal) => {
    setLoading(true);
    setErrorMsg('');
    try {
      const [settingsData, agentList] = await Promise.all([fetchSettings(signal), fetchAgentOptions(signal)]);
      setView(settingsData);
      setAgents(agentList || []);
      setPublicBaseURL(settingsData.public_base_url || '');
      setDefaultAgentID(settingsData.default_agent_id || '');
      setJevEnabled(Boolean(settingsData.jev_enabled));
      setJevBaseURL(settingsData.jev_base_url || '');
      setJevModel(settingsData.jev_model || '');
      setJevAPIKeyInput('');
    } catch (err) {
      if (err instanceof Error && err.message === 'Request aborted') return;
      setErrorMsg(err instanceof Error ? err.message : t('common.errorFallback'));
    } finally {
      setLoading(false);
    }
  }, [t]);

  useEffect(() => {
    const controller = new AbortController();
    void load(controller.signal);
    return () => controller.abort();
  }, [load]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setErrorMsg('');
    setSavedNotice(false);
    try {
      const updated = await saveSettings({
        default_agent_id: defaultAgentID || null,
        jev_enabled: jevEnabled,
        jev_base_url: jevBaseURL.trim(),
        jev_api_key: jevAPIKeyInput.trim() ? jevAPIKeyInput.trim() : null,
        jev_model: jevModel.trim(),
        public_base_url: publicBaseURL.trim(),
      });
      setView(updated);
      setJevAPIKeyInput('');
      setSavedNotice(true);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : t('common.errorFallback'));
    } finally {
      setSaving(false);
    }
  };

  if (loading) return <LoadingSpinner label={t('common.loading')} />;

  return (
    <div className="mx-auto max-w-2xl space-y-5">
      <div className="flex items-center justify-between">
        <h1 className="text-xl font-semibold tracking-tight text-ink">{t('settings.title')}</h1>
      </div>

      {errorMsg ? <ErrorBanner message={errorMsg} onRetry={() => void load()} retryLabel={t('common.retry')} /> : null}

      <form onSubmit={handleSubmit} className="space-y-5 rounded-xl border border-line bg-surface p-5">
        <Field label={t('settings.publicBaseUrl')}>
          <Input
            value={publicBaseURL}
            onChange={e => setPublicBaseURL(e.target.value)}
            placeholder="http://localhost:8080"
          />
        </Field>

        <Field label={t('settings.defaultAgent')}>
          <Select value={defaultAgentID} onChange={e => setDefaultAgentID(e.target.value)}>
            <option value="">{t('common.none')}</option>
            {agents
              .filter(a => a.status !== 'disabled')
              .map(a => (
                <option key={a.id} value={a.id}>
                  {a.name}
                </option>
              ))}
          </Select>
        </Field>

        <div className="border-t border-line pt-4">
          <label className="flex cursor-pointer items-center justify-between gap-3">
            <span className="text-sm font-medium text-ink">{t('settings.jevEnabled')}</span>
            <input
              type="checkbox"
              checked={jevEnabled}
              onChange={e => setJevEnabled(e.target.checked)}
              className="h-4 w-4 rounded border-line text-accent focus:ring-accent"
            />
          </label>
        </div>

        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('settings.jevBaseUrl')}>
            <Input
              value={jevBaseURL}
              onChange={e => setJevBaseURL(e.target.value)}
              placeholder="https://api.openai.com/v1"
            />
          </Field>
          <Field label={t('settings.jevModel')}>
            <Input value={jevModel} onChange={e => setJevModel(e.target.value)} placeholder="gpt-4o-mini" />
          </Field>
        </div>

        <Field label={t('settings.jevApiKey')}>
          <Input
            type="password"
            value={jevAPIKeyInput}
            onChange={e => setJevAPIKeyInput(e.target.value)}
            placeholder={
              view?.has_jev_api_key
                ? `${t('settings.jevApiKeySaved')}: ${view.jev_api_key_mask || '****'}`
                : ''
            }
          />
        </Field>

        <div className="flex items-center justify-between gap-3 pt-2">
          <span className="text-xs text-success">{savedNotice ? t('settings.saved') : ''}</span>
          <Button type="submit" variant="primary" loading={saving}>
            {saving ? t('common.saving') : t('common.save')}
          </Button>
        </div>
      </form>
    </div>
  );
};

export default SettingsPage;
