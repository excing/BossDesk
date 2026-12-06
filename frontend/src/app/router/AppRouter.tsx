import React, { useEffect, useState } from 'react';
import { SessionGate } from '../../features/auth/pages/SessionGate';
import { useSession } from '../providers/SessionProvider';
import { AuthenticatedShell } from '../shell/AuthenticatedShell';
import {
  pathByRoute,
  routeFromLocation,
  taskDeepLinkFromLocation,
  type AppRoute,
} from './routes';

const SIDEBAR_COLLAPSED_KEY = 'bossdesk.sidebar.collapsed.v1';

const readCollapsed = (): boolean => {
  if (typeof window === 'undefined') return false;
  try {
    return window.localStorage.getItem(SIDEBAR_COLLAPSED_KEY) === '1';
  } catch {
    return false;
  }
};

export const AppRouter: React.FC = () => {
  const { isLoggedIn, signOut } = useSession();
  const [activeRoute, setActiveRoute] = useState<AppRoute>(routeFromLocation);
  const [selectedTaskId, setSelectedTaskId] = useState<string | undefined>(taskDeepLinkFromLocation);
  const [collapsed, setCollapsed] = useState<boolean>(readCollapsed);

  useEffect(() => {
    const handlePopState = () => {
      setActiveRoute(routeFromLocation());
      setSelectedTaskId(taskDeepLinkFromLocation());
    };
    window.addEventListener('popstate', handlePopState);
    return () => window.removeEventListener('popstate', handlePopState);
  }, []);

  const navigate = (route: AppRoute, taskId?: string) => {
    const basePath = pathByRoute[route];
    const nextUrl = route === 'tasks' && taskId ? `${basePath}?task_id=${encodeURIComponent(taskId)}` : basePath;
    const currentUrl = `${window.location.pathname}${window.location.search}`;
    if (nextUrl !== currentUrl) {
      window.history.pushState({}, '', nextUrl);
    }
    setActiveRoute(route);
    setSelectedTaskId(route === 'tasks' ? taskId : undefined);
  };

  const handleToggleCollapsed = () => {
    setCollapsed(prev => {
      const next = !prev;
      try {
        window.localStorage.setItem(SIDEBAR_COLLAPSED_KEY, next ? '1' : '0');
      } catch {
        // Ignore storage errors.
      }
      return next;
    });
  };

  if (!isLoggedIn) {
    return <SessionGate />;
  }

  return (
    <AuthenticatedShell
      activeRoute={activeRoute}
      selectedTaskId={selectedTaskId}
      collapsed={collapsed}
      onToggleCollapsed={handleToggleCollapsed}
      onNavigate={route => navigate(route)}
      onOpenTask={taskId => navigate('tasks', taskId)}
      onLogout={signOut}
    />
  );
};
