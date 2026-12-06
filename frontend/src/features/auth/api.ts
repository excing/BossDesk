import type { AdminMe, LoginResult } from '../../shared/contract/types';
import { http } from '../../shared/http/client';

export const loginAdmin = (username: string, password: string): Promise<LoginResult> =>
  http.post<LoginResult>(
    '/api/v1/admin/auth/login',
    { username, password },
    { skipAuthLogout: true, skipAuthHeader: true },
  );

export const fetchAdminMe = (signal?: AbortSignal): Promise<AdminMe> =>
  http.get<AdminMe>('/api/v1/admin/auth/me', undefined, { signal });

export const changeAdminPassword = (oldPassword: string, newPassword: string): Promise<{ changed: boolean }> =>
  http.post<{ changed: boolean }>('/api/v1/admin/auth/change-password', {
    old_password: oldPassword,
    new_password: newPassword,
  });
