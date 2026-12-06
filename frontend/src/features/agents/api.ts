import type { AgentCreatedView, AgentView, Role, Team } from '../../shared/contract/types';
import { http } from '../../shared/http/client';

export interface SaveAgentPayload {
  name: string;
  capability_desc: string;
  webhook_url: string | null;
  webhook_secret: string | null;
  role_ids: string[];
  member_team_ids: string[];
  managed_team_ids: string[];
}

export const fetchAgents = (signal?: AbortSignal): Promise<AgentView[]> =>
  http.get<AgentView[]>('/api/v1/admin/agents', undefined, { signal });

export const fetchAgentRoleOptions = (signal?: AbortSignal): Promise<Role[]> =>
  http.get<Role[]>('/api/v1/admin/roles', undefined, { signal });

export const fetchAgentTeamOptions = (signal?: AbortSignal): Promise<Team[]> =>
  http.get<Team[]>('/api/v1/admin/teams', undefined, { signal });

export const createAgent = (payload: SaveAgentPayload): Promise<AgentCreatedView> =>
  http.post<AgentCreatedView>('/api/v1/admin/agents', payload);

export const updateAgent = (id: string, payload: SaveAgentPayload): Promise<AgentView> =>
  http.put<AgentView>(`/api/v1/admin/agents/${encodeURIComponent(id)}`, payload);

export const rotateAgentCredentials = (id: string): Promise<AgentCreatedView> =>
  http.post<AgentCreatedView>(`/api/v1/admin/agents/${encodeURIComponent(id)}/rotate-credentials`, {});

export const setAgentStatus = (id: string, status: 'active' | 'disabled'): Promise<AgentView> =>
  http.patch<AgentView>(`/api/v1/admin/agents/${encodeURIComponent(id)}/status`, { status });

export const deleteAgent = (id: string): Promise<{ deleted: boolean }> =>
  http.del<{ deleted: boolean }>(`/api/v1/admin/agents/${encodeURIComponent(id)}`);

export const fetchHandbookPreview = (initUrl: string, signal?: AbortSignal): Promise<string> => {
  let path = initUrl;
  try {
    path = new URL(initUrl, window.location.origin).pathname;
  } catch {
    // Keep raw path when URL parsing fails.
  }
  return http.get<string>(path, undefined, { signal, skipAuthHeader: true, skipAuthLogout: true });
};
