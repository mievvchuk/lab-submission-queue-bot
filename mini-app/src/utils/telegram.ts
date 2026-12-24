// Обгортка над Telegram WebApp: поза Telegram застосунок відкривається, але увійти без підпису не можна.

interface TelegramButton {
  show(): void;
  hide(): void;
  onClick(handler: () => void): void;
  offClick(handler: () => void): void;
}

export interface TelegramWebApp {
  initData: string;
  colorScheme: 'light' | 'dark';
  ready(): void;
  expand(): void;
  isVersionAtLeast(version: string): boolean;
  setHeaderColor(color: string): void;
  setBackgroundColor(color: string): void;
  onEvent(event: 'themeChanged', handler: () => void): void;
  BackButton: TelegramButton;
  HapticFeedback: {
    notificationOccurred(type: 'success' | 'error' | 'warning'): void;
    selectionChanged(): void;
  };
}

declare global {
  interface Window {
    Telegram?: { WebApp: TelegramWebApp };
  }
}

const app = () => window.Telegram?.WebApp;
const supports = (version: string) => app()?.isVersionAtLeast(version) ?? false;

/** Підписаний рядок. Його перевіряє сервер; initDataUnsafe не використовуємо. */
export const initData = () => app()?.initData ?? '';

export function startTelegram() {
  const applyTheme = () => {
    const system = window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
    document.documentElement.dataset.theme = initData() ? app()?.colorScheme : system;
    const color = getComputedStyle(document.documentElement).getPropertyValue('--paper').trim();
    if (supports('6.1') && color) {
      app()?.setHeaderColor(color);
      app()?.setBackgroundColor(color);
    }
  };
  applyTheme();
  app()?.onEvent('themeChanged', applyTheme);
  window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', applyTheme);
  app()?.ready();
  app()?.expand();
}

export function showBackButton(handler: () => void) {
  if (!supports('6.1')) return () => undefined;
  const button = app()?.BackButton;
  button?.onClick(handler);
  button?.show();
  return () => {
    button?.offClick(handler);
    button?.hide();
  };
}

export function haptic(type: 'success' | 'error' | 'select') {
  if (!supports('6.1')) return;
  if (type === 'select') app()?.HapticFeedback.selectionChanged();
  else app()?.HapticFeedback.notificationOccurred(type);
}
