import React, { useState } from 'react';
import { BookOpen } from 'lucide-react';
import { useI18n } from '../../../app/providers/I18nProvider';
import { Button, CopyButton, ErrorBanner, Input } from '../../../shared/ui/Controls';
import { Modal } from '../../../shared/ui/Modal';
import { fetchHandbookPreview } from '../api';

export interface InitLinkModalProps {
  initUrl: string | null;
  agentName: string;
  onClose: () => void;
}

export const InitLinkModal: React.FC<InitLinkModalProps> = ({ initUrl, agentName, onClose }) => {
  const { t } = useI18n();
  const [preview, setPreview] = useState('');
  const [loadingPreview, setLoadingPreview] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');

  const handleClose = () => {
    setPreview('');
    setErrorMsg('');
    onClose();
  };

  const handlePreview = async () => {
    if (!initUrl) return;
    setLoadingPreview(true);
    setErrorMsg('');
    try {
      const md = await fetchHandbookPreview(initUrl);
      setPreview(md);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : t('common.errorFallback'));
    } finally {
      setLoadingPreview(false);
    }
  };

  return (
    <Modal
      open={Boolean(initUrl)}
      onClose={handleClose}
      title={`${t('agents.initModalTitle')} · ${agentName}`}
      maxWidthClass="max-w-2xl"
    >
      {initUrl ? (
        <div className="space-y-4">
          <div className="space-y-1.5">
            <span className="block text-xs font-medium text-muted">{t('agents.initUrlLabel')}</span>
            <div className="flex flex-col gap-2 sm:flex-row">
              <Input readOnly value={initUrl} className="font-mono text-xs" />
              <div className="flex shrink-0 gap-2">
                <CopyButton value={initUrl} label={t('common.copy')} copiedLabel={t('common.copied')} />
                <Button size="sm" variant="secondary" loading={loadingPreview} onClick={() => void handlePreview()}>
                  <BookOpen className="h-3.5 w-3.5" />
                  <span>{t('agents.previewHandbook')}</span>
                </Button>
              </div>
            </div>
          </div>

          {errorMsg ? <ErrorBanner message={errorMsg} /> : null}

          {preview ? (
            <pre className="max-h-80 overflow-auto rounded-lg border border-line bg-canvas p-3 font-mono text-xs leading-relaxed text-ink">
              {preview}
            </pre>
          ) : null}

          <div className="flex justify-end pt-1">
            <Button variant="primary" onClick={handleClose}>
              {t('common.close')}
            </Button>
          </div>
        </div>
      ) : null}
    </Modal>
  );
};
