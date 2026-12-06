import type { AgentView, SettingsView, UpdateSettingsCommand } from '../../shared/contract/types';
import { http } from '../../shared/http/client';

export const fetchSettings = (signal?: AbortSignal): Promise<SettingsView> =>
  http.get<SettingsView>('/api/v1/admin/settings', undefined, { signal });

export const saveSettings = (cmd: UpdateSettingsCommand): Promise<SettingsView> =>
  http.put<SettingsView>('/api/v1/admin/settings', cmd);

export const fetchAgentOptions = (signal?: AbortSignal): Promise<AgentView[]> =>
  http.get<AgentView[]>('/api/v1/admin/agents', undefined, { signal });
