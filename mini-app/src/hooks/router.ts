import { useSyncExternalStore } from 'react';

// Розділів мало, тому досить історії браузера. Адреса: /app/queues/5 → ['queues', '5'].
const base = import.meta.env.BASE_URL;
const listeners = new Set<() => void>();
const notify = () => listeners.forEach((listener) => listener());

window.addEventListener('popstate', notify);

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

const current = () => window.location.pathname.slice(base.length);

export function navigate(path: string) {
  if (path === current()) return;
  window.history.pushState(null, '', base + path);
  window.scrollTo(0, 0);
  notify();
}

export function useRoute() {
  return useSyncExternalStore(subscribe, current).split('/').filter(Boolean);
}
