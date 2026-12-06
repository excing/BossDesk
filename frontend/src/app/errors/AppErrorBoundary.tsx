import React from 'react';
import { getActiveLocale } from '../../shared/i18n/locale';
import { translate } from '../../shared/i18n/messages';
import { Button } from '../../shared/ui/Controls';

interface State {
  hasError: boolean;
}

export class AppErrorBoundary extends React.Component<React.PropsWithChildren, State> {
  state: State = { hasError: false };

  static getDerivedStateFromError(): State {
    return { hasError: true };
  }

  render() {
    if (!this.state.hasError) {
      return this.props.children;
    }
    const locale = getActiveLocale();
    return (
      <main className="flex min-h-screen flex-col items-center justify-center gap-4 bg-canvas p-6 text-center">
        <p className="text-base font-medium text-ink">{translate(locale, 'error.boundaryTitle')}</p>
        <Button variant="primary" onClick={() => window.location.reload()}>
          {translate(locale, 'error.boundaryAction')}
        </Button>
      </main>
    );
  }
}
