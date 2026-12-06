import React, { createContext, useCallback, useContext, useEffect, useState } from 'react';
import { fetchAdminMe, loginAdmin } from '../../features/auth/api';
import {
  AUTH_EXPIRED_EVENT,
  clearStoredAuthToken,
  getStoredAuthToken,
  setStoredAuthToken,
} from '../../shared/http/client';

export interface SessionContextValue {
  checkingAuth: boolean;
  isLoggedIn: boolean;
  actorId: string;
  signIn: (username: string, password: string) => Promise<void>;
  signOut: () => void;
}

const SessionContext = createContext<SessionContextValue | undefined>(undefined);

export const SessionProvider: React.FC<React.PropsWithChildren> = ({ children }) => {
  const [checkingAuth, setCheckingAuth] = useState(true);
  const [isLoggedIn, setIsLoggedIn] = useState(false);
  const [actorId, setActorId] = useState('');

  const clearSession = useCallback(() => {
    clearStoredAuthToken();
    setIsLoggedIn(false);
    setActorId('');
  }, []);

  useEffect(() => {
    const token = getStoredAuthToken();
    if (!token) {
      setCheckingAuth(false);
    } else {
      const controller = new AbortController();
      let active = true;
      fetchAdminMe(controller.signal)
        .then(me => {
          if (!active) return;
          setIsLoggedIn(Boolean(me?.is_admin));
          setActorId(me?.actor_id || '');
        })
        .catch(() => {
          if (!active) return;
          clearSession();
        })
        .finally(() => {
          if (active) setCheckingAuth(false);
        });

      const handleExpired = () => clearSession();
      window.addEventListener(AUTH_EXPIRED_EVENT, handleExpired);
      return () => {
        active = false;
        controller.abort();
        window.removeEventListener(AUTH_EXPIRED_EVENT, handleExpired);
      };
    }

    const handleExpired = () => clearSession();
    window.addEventListener(AUTH_EXPIRED_EVENT, handleExpired);
    return () => window.removeEventListener(AUTH_EXPIRED_EVENT, handleExpired);
  }, [clearSession]);

  const signIn = useCallback(async (username: string, password: string) => {
    const res = await loginAdmin(username, password);
    setStoredAuthToken(res.token);
    setActorId(res.username);
    setIsLoggedIn(true);
  }, []);

  const signOut = useCallback(() => {
    clearSession();
  }, [clearSession]);

  return (
    <SessionContext.Provider value={{ checkingAuth, isLoggedIn, actorId, signIn, signOut }}>
      {children}
    </SessionContext.Provider>
  );
};

export const useSession = (): SessionContextValue => {
  const ctx = useContext(SessionContext);
  if (!ctx) throw new Error('useSession must be used within SessionProvider');
  return ctx;
};
