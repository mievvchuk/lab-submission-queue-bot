import { useEffect } from 'react';
import { usesCookies } from '../api/client';

const pollInterval = 15_000;

/** Викликає refresh, коли черга змінилася: через потік подій, а без нього — періодично. */
export function useLive(refresh: () => Promise<void>) {
  useEffect(() => {
    let connected = false;
    const update = () => {
      if (document.visibilityState === 'visible') void refresh();
    };
    const events = usesCookies() ? new EventSource('/api/events') : undefined;
    if (events) {
      let opened = false;
      events.onopen = () => {
        connected = true;
        if (opened) update(); // Поки з'єднання не було, зміни могли пройти повз.
        opened = true;
      };
      events.onerror = () => {
        connected = false;
      };
      events.addEventListener('queue', update);
    }
    const timer = window.setInterval(() => {
      if (!connected) update();
    }, pollInterval);
    document.addEventListener('visibilitychange', update);
    return () => {
      events?.close();
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', update);
    };
  }, [refresh]);
}
