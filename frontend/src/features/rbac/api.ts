import type { PermissionView, Role } from '../../shared/contract/types';
import { http } from '../../shared/http/client';

export interface SaveRolePayload {
  code: string;
  name: string;
  description: string;
  permissions: string[];
}

export const fetchPermissions = (signal?: AbortSignal): Promise<PermissionView[]> =>
  http.get<PermissionView[]>('/api/v1/admin/permissions', undefined, { signal });

export const fetchRoles = (signal?: AbortSignal): Promise<Role[]> =>
  http.get<Role[]>('/api/v1/admin/roles', undefined, { signal });

export const createRole = (payload: SaveRolePayload): Promise<Role> =>
  http.post<Role>('/api/v1/admin/roles', payload);

export const updateRole = (id: string, payload: SaveRolePayload): Promise<Role> =>
  http.put<Role>(`/api/v1/admin/roles/${encodeURIComponent(id)}`, payload);

export const deleteRole = (id: string): Promise<{ deleted: boolean }> =>
  http.del<{ deleted: boolean }>(`/api/v1/admin/roles/${encodeURIComponent(id)}`);
