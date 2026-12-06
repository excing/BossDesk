import React, { useState } from 'react';
import { useI18n } from '../../../app/providers/I18nProvider';
import { Button, Field, Input } from '../../../shared/ui/Controls';
import { Modal } from '../../../shared/ui/Modal';
import { changeAdminPassword } from '../api';

export interface ChangePasswordModalProps {
  open: boolean;
  onClose: () => void;
  onChanged: () => void;
}

export const ChangePasswordModal: React.FC<ChangePasswordModalProps> = ({ open, onClose, onChanged }) => {
  const { t } = useI18n();
  const [oldPassword, setOldPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrorMsg('');
    if (newPassword.length < 6) {
      setErrorMsg(t('auth.passwordTooShort'));
      return;
    }
    if (newPassword !== confirmPassword) {
      setErrorMsg(t('auth.passwordMismatch'));
      return;
    }
    setSubmitting(true);
    try {
      await changeAdminPassword(oldPassword, newPassword);
      setOldPassword('');
      setNewPassword('');
      setConfirmPassword('');
      onChanged();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : t('common.errorFallback'));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Modal open={open} onClose={onClose} title={t('nav.changePassword')}>
      <form id="change-password-form" className="space-y-4" onSubmit={handleSubmit}>
        <Field label={t('auth.oldPassword')}>
          <Input type="password" value={oldPassword} onChange={e => setOldPassword(e.target.value)} required />
        </Field>
        <Field label={t('auth.newPassword')}>
          <Input type="password" value={newPassword} onChange={e => setNewPassword(e.target.value)} required />
        </Field>
        <Field label={t('auth.confirmPassword')}>
          <Input type="password" value={confirmPassword} onChange={e => setConfirmPassword(e.target.value)} required />
        </Field>
        {errorMsg ? <p className="text-xs text-danger">{errorMsg}</p> : null}
        <div className="flex justify-end gap-2 pt-2">
          <Button variant="secondary" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" variant="primary" loading={submitting}>
            {submitting ? t('common.saving') : t('common.save')}
          </Button>
        </div>
      </form>
    </Modal>
  );
};
