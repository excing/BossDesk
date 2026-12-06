import React, { lazy, Suspense, useState } from 'react';
import {
  Bell,
  Bot,
  CheckSquare,
  Globe,
  KeyRound,
  LogOut,
  Monitor,
  Moon,
  PanelLeftClose,
  PanelLeftOpen,
  Settings,
  Shield,
  Sun,
  Users,
} from 'lucide-react';
import type { MessageKey } from '../../shared/i18n/messages';
import { LoadingSpinner } from '../../shared/ui/Controls';
import { useI18n } from '../providers/I18nProvider';
import { useTheme } from '../providers/ThemeProvider';
import type { AppRoute } from '../router/routes';

const TasksPage = lazy(() => import('../../features/tasks/pages/TasksPage'));
const AgentsPage = lazy(() => import('../../features/agents/pages/AgentsPage'));
const TeamsPage = lazy(() => import('../../features/teams/pages/TeamsPage'));
const RbacPage = lazy(() => import('../../features/rbac/pages/RbacPage'));
const EventsPage = lazy(() => import('../../features/events/pages/EventsPage'));
const SettingsPage = lazy(() => import('../../features/settings/pages/SettingsPage'));
const ChangePasswordModal = lazy(() =>
  import('../../features/auth/components/ChangePasswordModal').then(m => ({ default: m.ChangePasswordModal })),
);

interface NavItem {
  id: AppRoute;
  labelKey: MessageKey;
  icon: React.ComponentType<{ className?: string }>;
}

const NAV_ITEMS: NavItem[] = [
  { id: 'tasks', labelKey: 'nav.tasks', icon: CheckSquare },
  { id: 'agents', labelKey: 'nav.agents', icon: Bot },
  { id: 'teams', labelKey: 'nav.teams', icon: Users },
  { id: 'rbac', labelKey: 'nav.rbac', icon: Shield },
  { id: 'events', labelKey: 'nav.events', icon: Bell },
  { id: 'settings', labelKey: 'nav.settings', icon: Settings },
];

export interface AuthenticatedShellProps {
  activeRoute: AppRoute;
  selectedTaskId?: string;
  collapsed: boolean;
  onToggleCollapsed: () => void;
  onNavigate: (route: AppRoute) => void;
  onOpenTask: (taskId: string) => void;
  onLogout: () => void;
}

export const AuthenticatedShell: React.FC<AuthenticatedShellProps> = ({
  activeRoute,
  selectedTaskId,
  collapsed,
  onToggleCollapsed,
  onNavigate,
  onOpenTask,
  onLogout,
}) => {
  const { t, locale, toggleLocale } = useI18n();
  const { preference, cyclePreference } = useTheme();
  const [passwordModalOpen, setPasswordModalOpen] = useState(false);

  const ThemeIcon = preference === 'dark' ? Moon : preference === 'light' ? Sun : Monitor;
  const activeItem = NAV_ITEMS.find(i => i.id === activeRoute) ?? NAV_ITEMS[0];

  const renderPage = () => {
    switch (activeRoute) {
      case 'tasks':
        return <TasksPage initialTaskId={selectedTaskId} />;
      case 'agents':
        return <AgentsPage />;
      case 'teams':
        return <TeamsPage />;
      case 'rbac':
        return <RbacPage />;
      case 'events':
        return <EventsPage onOpenTask={onOpenTask} />;
      case 'settings':
        return <SettingsPage />;
    }
  };

  return (
    <div className="flex min-h-screen bg-canvas text-ink">
      {/* Desktop (>=1024px) & Tablet (768px-1023px icon rail) Sidebar */}
      <aside
        className={`hidden md:fixed md:inset-y-0 md:left-0 md:z-30 md:flex md:flex-col md:border-r md:border-line md:bg-surface transition-[width] duration-200 ${
          collapsed ? 'md:w-16' : 'md:w-16 lg:w-60'
        }`}
      >
        <div className="flex h-14 items-center justify-between border-b border-line px-3.5">
          <button
            type="button"
            onClick={() => onNavigate('tasks')}
            className="flex items-center gap-2.5 overflow-hidden text-left"
          >
            <img src="/static/favicon.svg" alt="" className="h-6 w-6 shrink-0 rounded-md" />
            <span
              className={`truncate text-sm font-semibold tracking-tight text-ink ${
                collapsed ? 'hidden' : 'hidden lg:inline'
              }`}
            >
              {t('app.name')}
            </span>
          </button>
          <button
            type="button"
            onClick={onToggleCollapsed}
            title={collapsed ? t('nav.expand') : t('nav.collapse')}
            aria-label={collapsed ? t('nav.expand') : t('nav.collapse')}
            className="hidden rounded-md p-1 text-muted hover:bg-subtle hover:text-ink lg:inline-flex"
          >
            {collapsed ? <PanelLeftOpen className="h-4 w-4" /> : <PanelLeftClose className="h-4 w-4" />}
          </button>
        </div>

        <nav className="flex-1 space-y-1 p-2" aria-label="Main">
          {NAV_ITEMS.map(item => {
            const Icon = item.icon;
            const active = item.id === activeRoute;
            return (
              <button
                key={item.id}
                type="button"
                onClick={() => onNavigate(item.id)}
                title={t(item.labelKey)}
                className={`flex h-9 w-full items-center gap-2.5 rounded-lg px-2.5 text-sm font-medium transition-colors ${
                  active
                    ? 'bg-accent/10 text-accent'
                    : 'text-muted hover:bg-subtle hover:text-ink'
                } ${collapsed ? 'justify-center' : 'justify-center lg:justify-start'}`}
              >
                <Icon className="h-4 w-4 shrink-0" />
                <span className={collapsed ? 'hidden' : 'hidden lg:inline'}>{t(item.labelKey)}</span>
              </button>
            );
          })}
        </nav>

        <div className="space-y-1 border-t border-line p-2">
          <button
            type="button"
            onClick={cyclePreference}
            title={t(`theme.${preference}`)}
            className={`flex h-9 w-full items-center gap-2.5 rounded-lg px-2.5 text-sm text-muted hover:bg-subtle hover:text-ink ${
              collapsed ? 'justify-center' : 'justify-center lg:justify-start'
            }`}
          >
            <ThemeIcon className="h-4 w-4 shrink-0" />
            <span className={collapsed ? 'hidden' : 'hidden lg:inline'}>{t(`theme.${preference}`)}</span>
          </button>

          <button
            type="button"
            onClick={toggleLocale}
            title={locale === 'zh-CN' ? t('locale.en') : t('locale.zh')}
            className={`flex h-9 w-full items-center gap-2.5 rounded-lg px-2.5 text-sm text-muted hover:bg-subtle hover:text-ink ${
              collapsed ? 'justify-center' : 'justify-center lg:justify-start'
            }`}
          >
            <Globe className="h-4 w-4 shrink-0" />
            <span className={collapsed ? 'hidden' : 'hidden lg:inline'}>
              {locale === 'zh-CN' ? t('locale.en') : t('locale.zh')}
            </span>
          </button>

          <button
            type="button"
            onClick={() => setPasswordModalOpen(true)}
            title={t('nav.changePassword')}
            className={`flex h-9 w-full items-center gap-2.5 rounded-lg px-2.5 text-sm text-muted hover:bg-subtle hover:text-ink ${
              collapsed ? 'justify-center' : 'justify-center lg:justify-start'
            }`}
          >
            <KeyRound className="h-4 w-4 shrink-0" />
            <span className={collapsed ? 'hidden' : 'hidden lg:inline'}>{t('nav.changePassword')}</span>
          </button>

          <button
            type="button"
            onClick={onLogout}
            title={t('nav.logout')}
            className={`flex h-9 w-full items-center gap-2.5 rounded-lg px-2.5 text-sm text-muted hover:bg-danger/10 hover:text-danger ${
              collapsed ? 'justify-center' : 'justify-center lg:justify-start'
            }`}
          >
            <LogOut className="h-4 w-4 shrink-0" />
            <span className={collapsed ? 'hidden' : 'hidden lg:inline'}>{t('nav.logout')}</span>
          </button>
        </div>
      </aside>

      {/* Main Content Wrapper */}
      <div
        className={`flex min-w-0 flex-1 flex-col transition-[padding] duration-200 ${
          collapsed ? 'md:pl-16' : 'md:pl-16 lg:pl-60'
        }`}
      >
        {/* Mobile (<768px) Top Bar */}
        <header className="sticky top-0 z-20 flex h-13 items-center justify-between border-b border-line bg-surface/95 px-4 py-2.5 backdrop-blur md:hidden">
          <div className="flex items-center gap-2">
            <img src="/static/favicon.svg" alt="" className="h-5 w-5 rounded" />
            <span className="text-sm font-semibold text-ink">{t(activeItem.labelKey)}</span>
          </div>
          <div className="flex items-center gap-1">
            <button
              type="button"
              onClick={cyclePreference}
              aria-label={t(`theme.${preference}`)}
              className="rounded-lg p-1.5 text-muted hover:bg-subtle hover:text-ink"
            >
              <ThemeIcon className="h-4 w-4" />
            </button>
            <button
              type="button"
              onClick={toggleLocale}
              aria-label={locale === 'zh-CN' ? t('locale.en') : t('locale.zh')}
              className="rounded-lg p-1.5 text-muted hover:bg-subtle hover:text-ink"
            >
              <Globe className="h-4 w-4" />
            </button>
            <button
              type="button"
              onClick={() => setPasswordModalOpen(true)}
              aria-label={t('nav.changePassword')}
              className="rounded-lg p-1.5 text-muted hover:bg-subtle hover:text-ink"
            >
              <KeyRound className="h-4 w-4" />
            </button>
            <button
              type="button"
              onClick={onLogout}
              aria-label={t('nav.logout')}
              className="rounded-lg p-1.5 text-muted hover:bg-danger/10 hover:text-danger"
            >
              <LogOut className="h-4 w-4" />
            </button>
          </div>
        </header>

        <main className="mx-auto w-full max-w-7xl flex-1 px-4 py-5 pb-24 sm:px-6 md:pb-8 lg:px-8">
          <Suspense fallback={<LoadingSpinner label={t('common.loading')} />}>{renderPage()}</Suspense>
        </main>
      </div>

      {/* Mobile (<768px) Bottom Tab Bar */}
      <nav
        aria-label="Mobile Navigation"
        className="fixed inset-x-0 bottom-0 z-30 flex items-center justify-around border-t border-line bg-surface/95 px-1 py-1.5 pb-[calc(0.375rem+env(safe-area-inset-bottom))] backdrop-blur md:hidden"
      >
        {NAV_ITEMS.map(item => {
          const Icon = item.icon;
          const active = item.id === activeRoute;
          return (
            <button
              key={item.id}
              type="button"
              onClick={() => onNavigate(item.id)}
              className={`flex min-w-0 flex-1 flex-col items-center gap-0.5 rounded-lg py-1 text-[11px] font-medium ${
                active ? 'text-accent' : 'text-muted'
              }`}
            >
              <Icon className="h-4 w-4" />
              <span className="truncate">{t(item.labelKey)}</span>
            </button>
          );
        })}
      </nav>

      {passwordModalOpen ? (
        <Suspense fallback={null}>
          <ChangePasswordModal
            open={passwordModalOpen}
            onClose={() => setPasswordModalOpen(false)}
            onChanged={() => {
              setPasswordModalOpen(false);
              onLogout();
            }}
          />
        </Suspense>
      ) : null}
    </div>
  );
};
