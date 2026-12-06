import React, { useEffect, useState } from 'react';
import { useI18n } from '../../../app/providers/I18nProvider';
import type { AgentView, Role, Team } from '../../../shared/contract/types';
import { Button, Field, Input, Textarea } from '../../../shared/ui/Controls';
import { Modal } from '../../../shared/ui/Modal';
import type { SaveAgentPayload } from '../api';

export interface AgentFormModalProps {
  open: boolean;
  editing: AgentView | null;
  roles: Role[];
  teams: Team[];
  onClose: () => void;
  onSubmit: (payload: SaveAgentPayload) => Promise<void>;
}

const CheckboxGroup: React.FC<{
  label: string;
  items: { id: string; name: string }[];
  selected: string[];
  emptyText: string;
  onToggle: (id: string) => void;
}> = ({ label, items, selected, emptyText, onToggle }) => (
  <div className="space-y-1.5">
    <span className="block text-xs font-medium text-muted">{label}</span>
    <div className="max-h-36 space-y-1 overflow-y-auto rounded-lg border border-line p-2">
      {items.length === 0 ? (
        <p className="py-1.5 text-center text-xs text-muted">{emptyText}</p>
      ) : (
        items.map(item => (
          <label key={item.id} className="flex cursor-pointer items-center gap-2 rounded-md px-2 py-1 hover:bg-subtle">
            <input
              type="checkbox"
              checked={selected.includes(item.id)}
              onChange={() => onToggle(item.id)}
              className="h-4 w-4 rounded border-line text-accent focus:ring-accent"
            />
            <span className="truncate text-xs text-ink">{item.name}</span>
          </label>
        ))
      )}
    </div>
  </div>
);

const toggleList = (list: string[], id: string): string[] =>
  list.includes(id) ? list.filter(item => item !== id) : [...list, id];

export const AgentFormModal: React.FC<AgentFormModalProps> = ({
  open,
  editing,
  roles,
  teams,
  onClose,
  onSubmit,
}) => {
  const { t } = useI18n();
  const [name, setName] = useState('');
  const [capabilityDesc, setCapabilityDesc] = useState('');
  const [webhookUrl, setWebhookUrl] = useState('');
  const [webhookSecret, setWebhookSecret] = useState('');
  const [roleIds, setRoleIds] = useState<string[]>([]);
  const [memberTeamIds, setMemberTeamIds] = useState<string[]>([]);
  const [managedTeamIds, setManagedTeamIds] = useState<string[]>([]);
  const [saving, setSaving] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');

  useEffect(() => {
    if (!open) return;
    setName(editing?.name || '');
    setCapabilityDesc(editing?.capability_desc || '');
    setWebhookUrl(editing?.webhook_url || '');
    setWebhookSecret('');
    setRoleIds([...(editing?.role_ids || [])]);
    setMemberTeamIds([...(editing?.member_team_ids || [])]);
    setManagedTeamIds([...(editing?.managed_team_ids || [])]);
    setErrorMsg('');
  }, [editing, open]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setErrorMsg('');
    try {
      await onSubmit({
        name: name.trim(),
        capability_desc: capabilityDesc.trim(),
        webhook_url: editing ? webhookUrl.trim() : webhookUrl.trim() || null,
        webhook_secret: webhookSecret.trim() ? webhookSecret.trim() : null,
        role_ids: roleIds,
        member_team_ids: memberTeamIds,
        managed_team_ids: managedTeamIds,
      });
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : t('common.errorFallback'));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      open={open}
      onClose={onClose}
      title={editing ? t('agents.edit') : t('agents.create')}
      maxWidthClass="max-w-2xl"
    >
      <form className="space-y-4" onSubmit={handleSubmit}>
        <Field label={t('agents.name')}>
          <Input value={name} onChange={e => setName(e.target.value)} required />
        </Field>
        <Field label={t('agents.capability')}>
          <Textarea value={capabilityDesc} onChange={e => setCapabilityDesc(e.target.value)} required />
        </Field>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('agents.webhookUrl')}>
            <Input value={webhookUrl} onChange={e => setWebhookUrl(e.target.value)} placeholder="https://..." />
          </Field>
          <Field label={t('agents.webhookSecret')}>
            <Input type="password" value={webhookSecret} onChange={e => setWebhookSecret(e.target.value)} />
          </Field>
        </div>

        <div className="grid gap-4 sm:grid-cols-3">
          <CheckboxGroup
            label={t('agents.roles')}
            items={roles}
            selected={roleIds}
            emptyText={t('common.empty')}
            onToggle={id => setRoleIds(prev => toggleList(prev, id))}
          />
          <CheckboxGroup
            label={t('agents.memberTeams')}
            items={teams}
            selected={memberTeamIds}
            emptyText={t('common.empty')}
            onToggle={id => setMemberTeamIds(prev => toggleList(prev, id))}
          />
          <CheckboxGroup
            label={t('agents.managedTeams')}
            items={teams}
            selected={managedTeamIds}
            emptyText={t('common.empty')}
            onToggle={id => setManagedTeamIds(prev => toggleList(prev, id))}
          />
        </div>

        {errorMsg ? <p className="text-xs text-danger">{errorMsg}</p> : null}

        <div className="flex justify-end gap-2 pt-2">
          <Button variant="secondary" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" variant="primary" loading={saving}>
            {saving ? t('common.saving') : t('common.save')}
          </Button>
        </div>
      </form>
    </Modal>
  );
};
