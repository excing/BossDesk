import type { AgentView, Team } from '../../shared/contract/types';
import { http } from '../../shared/http/client';

export interface SaveTeamPayload {
  name: string;
  description: string;
  member_ids: string[];
}

export const fetchTeams = (signal?: AbortSignal): Promise<Team[]> =>
  http.get<Team[]>('/api/v1/admin/teams', undefined, { signal });

export const fetchTeamAgentOptions = (signal?: AbortSignal): Promise<AgentView[]> =>
  http.get<AgentView[]>('/api/v1/admin/agents', undefined, { signal });

export const createTeam = (payload: SaveTeamPayload): Promise<Team> =>
  http.post<Team>('/api/v1/admin/teams', payload);

export const updateTeam = (id: string, payload: SaveTeamPayload): Promise<Team> =>
  http.put<Team>(`/api/v1/admin/teams/${encodeURIComponent(id)}`, payload);

export const deleteTeam = (id: string): Promise<{ deleted: boolean }> =>
  http.del<{ deleted: boolean }>(`/api/v1/admin/teams/${encodeURIComponent(id)}`);
