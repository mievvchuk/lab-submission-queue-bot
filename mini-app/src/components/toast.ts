import { useSyncExternalStore } from 'react';

export interface ToastMessage {
  id: number;
  text: string;
  kind: 'done' | 'error';
}

let message: ToastMessage | null = null;
let timer = 0;
let nextID = 1;
const listeners = new Set<() => void>();

function publish(next: ToastMessage | null) {
  message = next;
  listeners.forEach((listener) => listener());
}

export function showToast(text: string, kind: ToastMessage['kind'] = 'done') {
  window.clearTimeout(timer);
  publish({ id: nextID++, text, kind });
  timer = window.setTimeout(() => publish(null), kind === 'error' ? 6000 : 2500);
}

export const useToast = () =>
  useSyncExternalStore(
    (listener) => {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    () => message,
  );
