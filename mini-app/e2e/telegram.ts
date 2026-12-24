import { createHmac } from 'node:crypto';
import type { Browser, Page } from '@playwright/test';

const token = '123456:SYNTHETIC-TEST-TOKEN';
export const owner = 100;

function sign(id: number) {
  const fields = { auth_date: String(Math.floor(Date.now() / 1000)), user: JSON.stringify({ id }) };
  const text = Object.entries(fields)
    .map(([key, value]) => `${key}=${value}`)
    .sort()
    .join('\n');
  const key = createHmac('sha256', 'WebAppData').update(token).digest();
  return new URLSearchParams({ ...fields, hash: createHmac('sha256', key).update(text).digest('hex') }).toString();
}

interface Options {
  dark?: boolean;
  tour?: boolean;
  data?: string;
}

/** Відкриває застосунок так, ніби його запустив Telegram із підписаними даними користувача. */
export async function open(browser: Browser, id: number, path = '', { dark = false, tour = false, data = sign(id) }: Options = {}): Promise<Page> {
  const context = await browser.newContext();
  if (!tour) await context.addInitScript(() => localStorage.setItem('tour', 'seen')); // Інструкція закрила б сторінку в інших сценаріях.
  await context.route('https://telegram.org/js/telegram-web-app.js', (route) =>
    route.fulfill({
      contentType: 'text/javascript',
      body: `(() => {
        const button = { show() { window.backButton = true }, hide() { window.backButton = false }, onClick(f) { window.goBack = f }, offClick() {} };
        window.Telegram = { WebApp: {
          initData: ${JSON.stringify(data)}, colorScheme: ${JSON.stringify(dark ? 'dark' : 'light')},
          ready() {}, expand() {}, isVersionAtLeast: () => true, setHeaderColor() {}, setBackgroundColor() {}, onEvent() {},
          BackButton: button, HapticFeedback: { notificationOccurred() {}, selectionChanged() {} } } };
      })()`,
    }),
  );
  const page = await context.newPage();
  await page.goto(`/app/${path}`);
  return page;
}

/** Далі сторінка відкривається у звичайному браузері: скрипт Telegram є, а підписаних даних немає. */
export const withoutTelegram = (page: Page) => page.context().route('https://telegram.org/js/telegram-web-app.js', (route) => route.fulfill({ contentType: 'text/javascript', body: '' }));

export async function register(page: Page, name: string) {
  await page.getByLabel('Прізвище та ім’я').fill(name);
  await page.getByRole('button', { name: 'Зареєструватися' }).click();
  await page.getByRole('heading', { name: /Вітаємо/ }).waitFor();
}
