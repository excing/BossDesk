export type AppRoute = 'tasks' | 'agents' | 'teams' | 'rbac' | 'events' | 'settings';

export const routeByPath: Readonly<Record<string, AppRoute>> = {
  '/app/tasks': 'tasks',
  '/app/agents': 'agents',
  '/app/teams': 'teams',
  '/app/rbac': 'rbac',
  '/app/events': 'events',
  '/app/settings': 'settings',
};

export const pathByRoute: Readonly<Record<AppRoute, string>> = Object.fromEntries(
  Object.entries(routeByPath).map(([path, route]) => [route, path]),
) as Record<AppRoute, string>;

export const routeFromLocation = (): AppRoute => {
  if (typeof window === 'undefined') return 'tasks';
  return routeByPath[window.location.pathname] ?? 'tasks';
};

export const taskDeepLinkFromLocation = (): string | undefined => {
  if (typeof window === 'undefined') return undefined;
  const id = new URLSearchParams(window.location.search).get('task_id')?.trim();
  return id || undefined;
};
