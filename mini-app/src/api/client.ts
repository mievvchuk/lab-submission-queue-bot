import createClient, { type Middleware } from 'openapi-fetch';
import { initData } from '../utils/telegram';
import type { components, paths } from './schema';

export type Schema = components['schemas'];

/** Помилка з текстом, який можна показати студенту. */
export class ApiError extends Error {
  constructor(
    message: string,
    readonly code: string,
  ) {
    super(message);
  }
}

const offline = () => new ApiError('Немає зв’язку із сервером. Перевірте інтернет і спробуйте ще раз.', 'offline');

// Після входу сервер тримає сесію в HttpOnly cookie. Якщо вбудоване вікно не зберігає cookie,
// кожен запит підписується initData в заголовку. Обидва ключі живуть лише в пам'яті сторінки.
let csrf = '';
let signed = false;

export const usesCookies = () => !signed;

const authentication: Middleware = {
  onRequest({ request }) {
    if (signed) request.headers.set('Authorization', `tma ${initData()}`);
    else if (csrf) request.headers.set('X-CSRF-Token', csrf);
    return request;
  },
  onError: offline,
};

const client = createClient<paths>({ baseUrl: '/', credentials: 'same-origin' });
client.use(authentication);

interface Result<T> {
  data?: T;
  error?: unknown;
  response: Response;
}

/** Перетворює відповідь openapi-fetch на дані або ApiError. */
export async function read<T>(call: Promise<Result<T>>): Promise<T> {
  const { data, error, response } = await call;
  if (response.ok) return data as T;
  const details = (error as Partial<Schema['Error']> | undefined)?.error;
  throw new ApiError(details?.message ?? 'Сервер тимчасово недоступний. Спробуйте ще раз.', details?.code ?? 'unavailable');
}

/** Поза Telegram сесію створює вхід на сайті Telegram, тому тут лише перевіряємо, чи вона є. */
async function loginInBrowser() {
  const session = await read(client.GET('/api/auth'));
  csrf = session.csrf;
  if (csrf) return read(client.GET('/api/me'));
  if (session.browserLogin) throw new ApiError('Увійдіть тим самим акаунтом Telegram, яким користуєтеся в боті.', 'login');
  throw new ApiError('Відкрийте застосунок із меню бота в Telegram.', 'unauthorized');
}

export async function login() {
  signed = false;
  csrf = '';
  if (!initData()) return loginInBrowser();
  const session = await read(client.POST('/api/auth', { body: { initData: initData() } }));
  csrf = session.csrf;
  try {
    return await read(client.GET('/api/me'));
  } catch (error) {
    if (!(error instanceof ApiError) || error.code !== 'unauthorized') throw error;
    signed = true;
    return read(client.GET('/api/me'));
  }
}

export { client as api };
