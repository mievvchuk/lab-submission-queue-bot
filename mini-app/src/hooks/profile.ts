import { createContext, useContext } from 'react';
import type { Schema } from '../api/client';

export interface Session {
  profile: Schema['Profile'];
  setProfile: (profile: Schema['Profile']) => void;
}

export const SessionContext = createContext<Session | null>(null);

export function useSession() {
  const session = useContext(SessionContext);
  if (!session) throw new Error('useSession must be used after login');
  return session;
}
