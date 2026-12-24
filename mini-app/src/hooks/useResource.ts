import { useCallback, useEffect, useState } from 'react';
import { ApiError } from '../api/client';

// Останні відповіді: під час переходу між вкладками дані видно одразу, а потім вони оновлюються.
const cache = new Map<string, unknown>();

export interface Resource<T> {
  data?: T;
  error?: ApiError;
  reload: () => Promise<void>;
  set: (data: T) => void;
}

const asApiError = (error: unknown) =>
  error instanceof ApiError ? error : new ApiError('Щось пішло не так. Спробуйте ще раз.', 'internal');

/** Завантажує дані за ключем. load має бути стабільною функцією (useCallback або поза компонентом). */
export function useResource<T>(key: string, load: () => Promise<T>): Resource<T> {
  const [state, setState] = useState<{ key: string; data?: T; error?: ApiError }>({ key });
  const shown = state.key === key ? state : { key, data: undefined, error: undefined };

  const set = useCallback(
    (data: T) => {
      cache.set(key, data);
      setState({ key, data });
    },
    [key],
  );
  const reload = useCallback(async () => {
    try {
      set(await load());
    } catch (error) {
      setState((previous) => ({ key, data: previous.key === key ? previous.data : undefined, error: asApiError(error) }));
    }
  }, [key, load, set]);

  useEffect(() => {
     
    void reload();
  }, [reload]);

  return { data: shown.data ?? (cache.get(key) as T | undefined), error: shown.error, reload, set };
}

export const clearCache = () => cache.clear();
