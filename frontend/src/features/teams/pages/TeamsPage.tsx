import React, { useCallback, useEffect, useState } from 'react';
import { Pencil, Plus, Trash2 } from 'lucide-react';
import { useI18n } from '../../../app/providers/I18nProvider';
import type { AgentView, Team } from '../../../shared/contract/types';
import { Badge } from '../../../shared/ui/Badge';
import { Button, EmptyState, ErrorBanner, Field, Input, LoadingSpinner, Textarea } from '../../../shared/ui/Controls';
import { Modal } from '../../../shared/ui/Modal';
import { createTeam, deleteTeam, fetchTeamAgentOptions, fetchTeams, updateTeam } from '../api';

const TeamsPage: React.FC = () => {
  const { t } = useI18n();
  const [teams, setTeams] = useState<Team[]>([]);
  const [agents, setAgents] = useState<AgentView[]>([]);
  const [loading, setLoading] = useState(true);
  const [errorMsg, setErrorMsg] = useState('');

  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<Team | null>(null);
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [memberIDs, setMemberIDs] = useState<string[]>([]);
  const [saving, setSaving] = useState(false);
  const [formError, setFormError] = useState('');

  const load = useCallback(async (signal?: AbortSignal) => {
    setLoading(true);
    setErrorMsg('');
    try {
      const [teamList, agentList] = await Promise.all([fetchTeams(signal), fetchTeamAgentOptions(signal)]);
      setTeams(teamList || []);
      setAgents(agentList || []);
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

  const openCreate = () => {
    setEditing(null);
    setName('');
    setDescription('');
    setMemberIDs([]);
    setFormError('');
    setModalOpen(true);
  };

  const openEdit = (team: Team) => {
    setEditing(team);
    setName(team.name);
    setDescription(team.description);
    setMemberIDs([...(team.member_ids || [])]);
    setFormError('');
    setModalOpen(true);
  };

  const toggleMember = (id: string) => {
    setMemberIDs(prev => (prev.includes(id) ? prev.filter(x => x !== id) : [...prev, id]));
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setFormError('');
    try {
      const payload = { name: name.trim(), description: description.trim(), member_ids: memberIDs };
      if (editing) {
        await updateTeam(editing.id, payload);
      } else {
        await createTeam(payload);
      }
      setModalOpen(false);
      await load();
    } catch (err) {
      setFormError(err instanceof Error ? err.message : t('common.errorFallback'));
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async (team: Team) => {
    if (!window.confirm(t('teams.deleteConfirm'))) return;
    try {
      await deleteTeam(team.id);
      await load();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : t('common.errorFallback'));
    }
  };

  const agentNameMap = new Map(agents.map(a => [a.id, a.name]));

  if (loading) return <LoadingSpinner label={t('common.loading')} />;

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between gap-3">
        <h1 className="text-xl font-semibold tracking-tight text-ink">{t('teams.title')}</h1>
        <Button variant="primary" size="sm" onClick={openCreate}>
          <Plus className="h-4 w-4" />
          <span>{t('teams.create')}</span>
        </Button>
      </div>

      {errorMsg ? <ErrorBanner message={errorMsg} onRetry={() => void load()} retryLabel={t('common.retry')} /> : null}

      {teams.length === 0 ? (
        <EmptyState title={t('common.empty')} />
      ) : (
        <div className="grid gap-3 md:grid-cols-2 lg:grid-cols-3">
          {teams.map(team => (
            <article key={team.id} className="flex flex-col justify-between rounded-xl border border-line bg-surface p-4">
              <div className="space-y-3">
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0">
                    <h2 className="truncate text-sm font-semibold text-ink">{team.name}</h2>
                    <p className="text-xs text-muted tabular-nums">
                      {t('teams.memberCount')}: {(team.member_ids || []).length}
                    </p>
                  </div>
                  <div className="flex items-center gap-1">
                    <Button size="sm" variant="ghost" onClick={() => openEdit(team)} aria-label={t('common.edit')}>
                      <Pencil className="h-3.5 w-3.5" />
                    </Button>
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => void handleDelete(team)}
                      aria-label={t('common.delete')}
                      className="text-danger hover:bg-danger/10"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </Button>
                  </div>
                </div>
                {team.description ? <p className="text-xs leading-relaxed text-muted">{team.description}</p> : null}
                <div className="flex flex-wrap gap-1.5">
                  {(team.member_ids || []).map(id => (
                    <Badge key={id} tone="neutral">
                      {agentNameMap.get(id) || id}
                    </Badge>
                  ))}
                </div>
              </div>
            </article>
          ))}
        </div>
      )}

      <Modal
        open={modalOpen}
        onClose={() => setModalOpen(false)}
        title={editing ? t('teams.edit') : t('teams.create')}
      >
        <form className="space-y-4" onSubmit={handleSave}>
          <Field label={t('teams.name')}>
            <Input value={name} onChange={e => setName(e.target.value)} required />
          </Field>
          <Field label={t('teams.description')}>
            <Textarea value={description} onChange={e => setDescription(e.target.value)} />
          </Field>
          <div className="space-y-2">
            <span className="block text-xs font-medium text-muted">{t('teams.members')}</span>
            <div className="max-h-52 space-y-1 overflow-y-auto rounded-lg border border-line p-2.5">
              {agents.length === 0 ? (
                <p className="py-2 text-center text-xs text-muted">{t('common.empty')}</p>
              ) : (
                agents.map(a => (
                  <label key={a.id} className="flex cursor-pointer items-center gap-2 rounded-md px-2 py-1.5 hover:bg-subtle">
                    <input
                      type="checkbox"
                      checked={memberIDs.includes(a.id)}
                      onChange={() => toggleMember(a.id)}
                      className="h-4 w-4 rounded border-line text-accent focus:ring-accent"
                    />
                    <span className="text-sm text-ink">{a.name}</span>
                  </label>
                ))
              )}
            </div>
          </div>
          {formError ? <p className="text-xs text-danger">{formError}</p> : null}
          <div className="flex justify-end gap-2 pt-2">
            <Button variant="secondary" onClick={() => setModalOpen(false)}>
              {t('common.cancel')}
            </Button>
            <Button type="submit" variant="primary" loading={saving}>
              {saving ? t('common.saving') : t('common.save')}
            </Button>
          </div>
        </form>
      </Modal>
    </div>
  );
};

export default TeamsPage;
