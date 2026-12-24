import { beforeEach, expect, it, vi } from 'vitest';

const profile = { name: 'Коваль Ольга', subgroup: 1, group: 'ТЕСТ-1', admin: false, owner: false, title: '', settings: { schedule: true, swaps: true, labs: false } };
const denied = () => Response.json({ error: { code: 'unauthorized', message: 'Відкрийте застосунок із меню бота' } }, { status: 401 });

const requests: Request[] = [];

/** Імпортує клієнт заново: ключі сесії живуть у модулі. */
async function start(answer: (request: Request) => Response) {
  vi.stubGlobal('fetch', (request: Request) => {
    requests.push(request);
    return Promise.resolve(answer(request));
  });
  vi.resetModules();
  return import('./client');
}

beforeEach(() => {
  requests.length = 0;
  // Node вимагає повної адреси в Request, а браузер доповнює її сам.
  const Original = Request;
  vi.stubGlobal('Request', class extends Original {
    constructor(input: RequestInfo | URL, init?: RequestInit) {
      super(typeof input === 'string' ? new URL(input, 'https://queue.example') : input, init);
    }
  });
  window.Telegram = { WebApp: { initData: 'signed-data' } } as never;
});

it('uses a cookie session with a CSRF key', async () => {
  const { api, login, read, usesCookies } = await start((request) => Response.json(request.url.endsWith('/auth') ? { csrf: 'key' } : profile));
  expect(await login()).toEqual(profile);
  await read(api.PATCH('/api/me', { body: { subgroup: 2 } }));
  expect(usesCookies()).toBe(true);
  expect(requests.at(-1)?.headers.get('X-CSRF-Token')).toBe('key');
  expect(requests.every((request) => !request.url.includes('signed-data'))).toBe(true);
});

it('uses the browser session outside Telegram', async () => {
  window.Telegram = undefined;
  const entered = await start((request) => Response.json(request.url.endsWith('/auth') ? { csrf: 'key', browserLogin: true } : profile));
  expect(await entered.login()).toEqual(profile);
  const stranger = await start(() => Response.json({ csrf: '', browserLogin: true }));
  await expect(stranger.login()).rejects.toMatchObject({ code: 'login' });
});

it('signs every request when cookies are blocked', async () => {
  const { login, usesCookies } = await start((request) => {
    if (request.url.endsWith('/auth')) return Response.json({ csrf: 'key' });
    return request.headers.get('Authorization') === 'tma signed-data' ? Response.json(profile) : denied();
  });
  expect(await login()).toEqual(profile);
  expect(usesCookies()).toBe(false);
});

it('shows the server message and survives a broken answer', async () => {
  const first = await start(denied);
  await expect(first.login()).rejects.toMatchObject({ code: 'unauthorized', message: 'Відкрийте застосунок із меню бота' });
  const second = await start(() => new Response('<html>502</html>', { status: 502 }));
  await expect(second.login()).rejects.toMatchObject({ code: 'unavailable' });
});

it('explains a lost connection', async () => {
  const { login } = await start(() => {
    throw new TypeError('Failed to fetch');
  });
  await expect(login()).rejects.toMatchObject({ code: 'offline' });
});
