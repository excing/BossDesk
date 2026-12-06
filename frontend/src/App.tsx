import React from 'react';
import { AppErrorBoundary } from './app/errors/AppErrorBoundary';
import { I18nProvider } from './app/providers/I18nProvider';
import { SessionProvider } from './app/providers/SessionProvider';
import { ThemeProvider } from './app/providers/ThemeProvider';
import { AppRouter } from './app/router/AppRouter';

const App: React.FC = () => (
  <AppErrorBoundary>
    <ThemeProvider>
      <I18nProvider>
        <SessionProvider>
          <AppRouter />
        </SessionProvider>
      </I18nProvider>
    </ThemeProvider>
  </AppErrorBoundary>
);

export default App;
