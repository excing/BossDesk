import React, { useCallback, useEffect, useState } from 'react';
import { KeyRound, Pencil, Plus, Power, Trash2 } from 'lucide-react';
import { useI18n } from '../../../app/providers/I18nProvider';
import type { AgentView, Role, Team } from '../../../shared/contract/types';
import { formatTimestamp } from '../../../shared/format/date';
import { Badge } from '../../../shared/ui/Badge';
import { Button, EmptyState, ErrorBanner, LoadingSpinner } from '../../../shared/ui/Controls';
import { AGENT_STATUS_META } from '../../../shared/ui/statusMeta';
import {
  createAgent,
  deleteAgent,
  fetchAgentRoleOptions,
  fetchAgentTeamOptions,
  fetchAgents,
  rotateAgentCredentials,
  setAgentStatus,
  updateAgent,
  type SaveAgentPayload,
} from '../api';
import { AgentFormModal } from '../components/AgentFormModal';
import { InitLinkModal } from '../components/InitLinkModal';

const AgentsPage: React.FC = () => {
  const { t, locale } = useI18n();
  const [agents, setAgents] = useState<AgentView[]>([]);
  const [roles, setRoles] = useState<Role[]>([]);
  const [teams, setTeams] = useState<Team[]>([]);
  const [loading, setLoading] = useState(true);
  const [errorMsg, setErrorMsg] = useState('');

  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<AgentView | null>(null);
  const [issuedInit, setIssuedInit] = useState<{ url: string; name: string } | null>(null);

  const load = useCallback(async (signal?: AbortSignal) => {
    setLoading(true);
    setErrorMsg('');
    try {
      const [agentList, roleList, teamList] = await Promise.all([
        fetchAgents(signal),
        fetchAgentRoleOptions(signal),
        fetchAgentTeamOptions(signal),
      ]);
      setAgents(agentList || []);
      setRoles(roleList || []);
      setTeams(teamList || []);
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

  const roleMap = new Map(roles.map(r => [r.id, r.name]));

  const handleSave = async (payload: SaveAgentPayload) => {
    if (editing) {
      await updateAgent(editing.id, payload);
      setFormOpen(false);
      await load();
      return;
    }
    const created = await createAgent(payload);
    setFormOpen(false);
    await load();
    setIssuedInit({ url: created.init_url, name: created.agent.name });
  };

  const handleToggleStatus = async (agent: AgentView) => {
    const target = agent.status === 'disabled' ? 'active' : 'disabled';
    try {
      await setAgentStatus(agent.id, target);
      await load();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : t('common.errorFallback'));
    }
  };

  const handleRotate = async (agent: AgentView) => {
    if (!window.confirm(t('agents.rotateConfirm'))) return;
    try {
      const rotated = await rotateAgentCredentials(agent.id);
      await load();
      setIssuedInit({ url: rotated.init_url, name: rotated.agent.name });
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : t('common.errorFallback'));
    }
  };

  const handleDelete = async (agent: AgentView) => {
    if (!window.confirm(t('agents.deleteConfirm'))) return;
    try {
      await deleteAgent(agent.id);
      await load();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : t('common.errorFallback'));
    }
  };

  if (loading) return <LoadingSpinner label={t('common.loading')} />;

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between gap-3">
        <h1 className="text-xl font-semibold tracking-tight text-ink">{t('agents.title')}</h1>
        <Button
          variant="primary"
          size="sm"
          onClick={() => {
            setEditing(null);
            setFormOpen(true);
          }}
        >
          <Plus className="h-4 w-4" />
          <span>{t('agents.create')}</span>
        </Button>
      </div>

      {errorMsg ? <ErrorBanner message={errorMsg} onRetry={() => void load()} retryLabel={t('common.retry')} /> : null}

      {agents.length === 0 ? (
        <EmptyState title={t('common.empty')} />
      ) : (
        <>
          {/* Desktop & Tablet Table */}
          <div className="hidden overflow-x-auto rounded-xl border border-line bg-surface md:block">
            <table className="w-full border-collapse text-left text-sm">
              <thead>
                <tr className="border-b border-line text-xs font-medium text-muted">
                  <th className="px-4 py-3">{t('agents.name')}</th>
                  <th className="px-4 py-3">{t('common.status')}</th>
                  <th className="px-4 py-3">{t('agents.roles')}</th>
                  <th className="px-4 py-3">{t('agents.keyPrefix')}</th>
                  <th className="px-4 py-3">{t('agents.lastSeen')}</th>
                  <th className="px-4 py-3 text-right">{t('common.actions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {agents.map(agent => {
                  const statusMeta = AGENT_STATUS_META[agent.status];
                  return (
                    <tr key={agent.id} className="hover:bg-subtle/50">
                      <td className="max-w-xs px-4 py-3">
                        <div className="font-medium text-ink">{agent.name}</div>
                        <div className="truncate text-xs text-muted">{agent.capability_desc}</div>
                      </td>
                      <td className="px-4 py-3">
                        <Badge tone={statusMeta.tone} dotClass={statusMeta.dotClass}>
                          {t(statusMeta.labelKey)}
                        </Badge>
                      </td>
                      <td className="px-4 py-3">
                        <div className="flex flex-wrap gap-1">
                          {(agent.role_ids || []).map(rid => (
                            <Badge key={rid} tone="neutral">
                              {roleMap.get(rid) || rid}
                            </Badge>
                          ))}
                        </div>
                      </td>
                      <td className="px-4 py-3 font-mono text-xs text-muted">{agent.api_key_prefix}…</td>
                      <td className="px-4 py-3 text-xs text-muted tabular-nums">
                        {formatTimestamp(agent.last_seen_at, locale)}
                      </td>
                      <td className="px-4 py-3">
                        <div className="flex justify-end gap-1">
                          <Button
                            size="sm"
                            variant="ghost"
                            title={t('common.edit')}
                            onClick={() => {
                              setEditing(agent);
                              setFormOpen(true);
                            }}
                          >
                            <Pencil className="h-3.5 w-3.5" />
                          </Button>
                          <Button
                            size="sm"
                            variant="ghost"
                            title={agent.status === 'disabled' ? t('agents.enable') : t('agents.disable')}
                            onClick={() => void handleToggleStatus(agent)}
                          >
                            <Power className="h-3.5 w-3.5" />
                          </Button>
                          <Button
                            size="sm"
                            variant="ghost"
                            title={t('agents.rotate')}
                            onClick={() => void handleRotate(agent)}
                          >
                            <KeyRound className="h-3.5 w-3.5" />
                          </Button>
                          <Button
                            size="sm"
                            variant="ghost"
                            title={t('common.delete')}
                            onClick={() => void handleDelete(agent)}
                            className="text-danger hover:bg-danger/10"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </Button>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>

          {/* Mobile Card List */}
          <div className="space-y-3 md:hidden">
            {agents.map(agent => {
              const statusMeta = AGENT_STATUS_META[agent.status];
              return (
                <article key={agent.id} className="space-y-3 rounded-xl border border-line bg-surface p-4">
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0">
                      <h2 className="truncate text-sm font-semibold text-ink">{agent.name}</h2>
                      <p className="mt-0.5 line-clamp-2 text-xs text-muted">{agent.capability_desc}</p>
                    </div>
                    <Badge tone={statusMeta.tone} dotClass={statusMeta.dotClass}>
                      {t(statusMeta.labelKey)}
                    </Badge>
                  </div>
                  <div className="flex flex-wrap gap-1">
                    {(agent.role_ids || []).map(rid => (
                      <Badge key={rid} tone="neutral">
                        {roleMap.get(rid) || rid}
                      </Badge>
                    ))}
                  </div>
                  <div className="flex items-center justify-between border-t border-line pt-2.5 text-xs text-muted">
                    <span className="font-mono">{agent.api_key_prefix}…</span>
                    <div className="flex items-center gap-1">
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() => {
                          setEditing(agent);
                          setFormOpen(true);
                        }}
                      >
                        <Pencil className="h-3.5 w-3.5" />
                      </Button>
                      <Button size="sm" variant="ghost" onClick={() => void handleToggleStatus(agent)}>
                        <Power className="h-3.5 w-3.5" />
                      </Button>
                      <Button size="sm" variant="ghost" onClick={() => void handleRotate(agent)}>
                        <KeyRound className="h-3.5 w-3.5" />
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() => void handleDelete(agent)}
                        className="text-danger"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </Button>
                    </div>
                  </div>
                </article>
              );
            })}
          </div>
        </>
      )}

      <AgentFormModal
        open={formOpen}
        editing={editing}
        roles={roles}
        teams={teams}
        onClose={() => setFormOpen(false)}
        onSubmit={handleSave}
      />

      <InitLinkModal
        initUrl={issuedInit?.url || null}
        agentName={issuedInit?.name || ''}
        onClose={() => setIssuedInit(null)}
      />
    </div>
  );
};

export default AgentsPage;
