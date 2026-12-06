import React, { useCallback, useEffect, useState } from 'react';
import { Pencil, Plus, Trash2 } from 'lucide-react';
import { useI18n } from '../../../app/providers/I18nProvider';
import type { PermissionView, Role } from '../../../shared/contract/types';
import { Badge } from '../../../shared/ui/Badge';
import { Button, EmptyState, ErrorBanner, Field, Input, LoadingSpinner, Textarea } from '../../../shared/ui/Controls';
import { Modal } from '../../../shared/ui/Modal';
import { createRole, deleteRole, fetchPermissions, fetchRoles, updateRole } from '../api';

const RbacPage: React.FC = () => {
  const { t, locale } = useI18n();
  const [roles, setRoles] = useState<Role[]>([]);
  const [permissions, setPermissions] = useState<PermissionView[]>([]);
  const [loading, setLoading] = useState(true);
  const [errorMsg, setErrorMsg] = useState('');

  const [editing, setEditing] = useState<Role | null>(null);
  const [modalOpen, setModalOpen] = useState(false);
  const [code, setCode] = useState('');
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [selectedPerms, setSelectedPerms] = useState<string[]>([]);
  const [saving, setSaving] = useState(false);
  const [formError, setFormError] = useState('');

  const load = useCallback(async (signal?: AbortSignal) => {
    setLoading(true);
    setErrorMsg('');
    try {
      const [roleList, permList] = await Promise.all([fetchRoles(signal), fetchPermissions(signal)]);
      setRoles(roleList || []);
      setPermissions(permList || []);
    } catch (err) {
      if (err instanceof Error && err.message === 'Request aborted') return;
      setErrorMsg(err instanceof Error ? err.message : t('common.errorFallback'));
    } finally {
      setLoading(false);
    }
  }, [t, locale]);

  useEffect(() => {
    const controller = new AbortController();
    void load(controller.signal);
    return () => controller.abort();
  }, [load]);

  const openCreate = () => {
    setEditing(null);
    setCode('');
    setName('');
    setDescription('');
    setSelectedPerms([]);
    setFormError('');
    setModalOpen(true);
  };

  const openEdit = (role: Role) => {
    setEditing(role);
    setCode(role.code);
    setName(role.name);
    setDescription(role.description);
    setSelectedPerms([...(role.permissions || [])]);
    setFormError('');
    setModalOpen(true);
  };

  const togglePerm = (permCode: string) => {
    setSelectedPerms(prev =>
      prev.includes(permCode) ? prev.filter(p => p !== permCode) : [...prev, permCode],
    );
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setFormError('');
    try {
      const payload = { code: code.trim(), name: name.trim(), description: description.trim(), permissions: selectedPerms };
      if (editing) {
        await updateRole(editing.id, payload);
      } else {
        await createRole(payload);
      }
      setModalOpen(false);
      await load();
    } catch (err) {
      setFormError(err instanceof Error ? err.message : t('common.errorFallback'));
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async (role: Role) => {
    if (!window.confirm(t('rbac.deleteConfirm'))) return;
    try {
      await deleteRole(role.id);
      await load();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : t('common.errorFallback'));
    }
  };

  const permMap = new Map(permissions.map(p => [p.code, p.name]));

  if (loading) return <LoadingSpinner label={t('common.loading')} />;

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between gap-3">
        <h1 className="text-xl font-semibold tracking-tight text-ink">{t('rbac.title')}</h1>
        <Button variant="primary" size="sm" onClick={openCreate}>
          <Plus className="h-4 w-4" />
          <span>{t('rbac.createRole')}</span>
        </Button>
      </div>

      {errorMsg ? <ErrorBanner message={errorMsg} onRetry={() => void load()} retryLabel={t('common.retry')} /> : null}

      {roles.length === 0 ? (
        <EmptyState title={t('common.empty')} />
      ) : (
        <div className="grid gap-3 md:grid-cols-2 lg:grid-cols-3">
          {roles.map(role => (
            <article key={role.id} className="flex flex-col justify-between rounded-xl border border-line bg-surface p-4">
              <div className="space-y-3">
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <h2 className="truncate text-sm font-semibold text-ink">{role.name}</h2>
                      {role.is_system ? <Badge tone="accent">{t('rbac.systemRole')}</Badge> : null}
                    </div>
                    <p className="font-mono text-xs text-muted">{role.code}</p>
                  </div>
                  <div className="flex items-center gap-1">
                    <Button size="sm" variant="ghost" onClick={() => openEdit(role)} aria-label={t('common.edit')}>
                      <Pencil className="h-3.5 w-3.5" />
                    </Button>
                    {!role.is_system ? (
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() => void handleDelete(role)}
                        aria-label={t('common.delete')}
                        className="text-danger hover:bg-danger/10"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </Button>
                    ) : null}
                  </div>
                </div>
                {role.description ? <p className="text-xs leading-relaxed text-muted">{role.description}</p> : null}
                <div className="flex flex-wrap gap-1.5">
                  {(role.permissions || []).map(p => (
                    <Badge key={p} tone="neutral">
                      {permMap.get(p) || p}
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
        title={editing ? t('rbac.editRole') : t('rbac.createRole')}
        maxWidthClass="max-w-xl"
      >
        <form className="space-y-4" onSubmit={handleSave}>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('rbac.roleCode')}>
              <Input
                value={code}
                onChange={e => setCode(e.target.value)}
                disabled={Boolean(editing?.is_system)}
                required
              />
            </Field>
            <Field label={t('rbac.roleName')}>
              <Input value={name} onChange={e => setName(e.target.value)} required />
            </Field>
          </div>
          <Field label={t('rbac.roleDesc')}>
            <Textarea value={description} onChange={e => setDescription(e.target.value)} />
          </Field>
          <div className="space-y-2">
            <span className="block text-xs font-medium text-muted">{t('rbac.permissions')}</span>
            <div className="grid max-h-60 gap-2 overflow-y-auto rounded-lg border border-line p-3 sm:grid-cols-2">
              {permissions.map(p => (
                <label key={p.code} className="flex cursor-pointer items-start gap-2 rounded-md p-1.5 hover:bg-subtle">
                  <input
                    type="checkbox"
                    checked={selectedPerms.includes(p.code)}
                    onChange={() => togglePerm(p.code)}
                    className="mt-0.5 h-4 w-4 rounded border-line text-accent focus:ring-accent"
                  />
                  <span className="min-w-0">
                    <span className="block text-xs font-medium text-ink">{p.name}</span>
                    <span className="block text-[11px] text-muted">{p.description}</span>
                  </span>
                </label>
              ))}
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

export default RbacPage;
