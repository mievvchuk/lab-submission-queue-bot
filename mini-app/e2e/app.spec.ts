import { expect, test, type Page } from '@playwright/test';
import { open, owner, register, withoutTelegram } from './telegram';

test.describe.configure({ mode: 'serial' });

let boss: Page;
let olha: Page;
let pavlo: Page;
const problems: string[] = [];

test.beforeAll(async ({ browser }) => {
  boss = await open(browser, owner);
  olha = await open(browser, 7);
  pavlo = await open(browser, 8, '', { dark: true });
  for (const page of [boss, olha, pavlo]) {
    page.on('pageerror', (error) => problems.push(error.message));
    page.on('console', (message) => {
      if (message.type() === 'error' && !message.text().includes('status of 4')) problems.push(message.text());
    });
  }
});

test.afterAll(() => expect(problems).toEqual([]));

const tab = (page: Page, name: string) => page.getByRole('navigation').getByRole('button', { name }).click();
const toast = (page: Page, text: string) => expect(page.locator('[popover]')).toContainText(text);

/** Знімок для перегляду людиною. Анімації завершено, сповіщення сховано. */
async function capture(page: Page, name: string) {
  await page.screenshot({ path: `test-results/screens/${name}.png`, animations: 'disabled', style: '[popover] { visibility: hidden; }' });
}

test('new students register', async () => {
  await register(boss, 'Власник Бота');
  await register(olha, 'Коваль Ольга');
  await register(pavlo, 'Мельник Павло');
  await expect(olha.getByText('Ви ще не записані в жодну чергу.')).toBeVisible();
  await expect(olha.getByText('Керувати')).toHaveCount(0);
});

test('a student opens a queue and joins with one tap', async () => {
  await tab(olha, 'Черга');
  await olha.getByRole('button', { name: 'Створити' }).click();
  await olha.getByRole('button', { name: 'Основи веброзробки' }).click();
  await olha.getByRole('button', { name: 'На парі' }).click();
  await olha.getByRole('button', { name: 'Записатися: ЛР 1, 20 хв' }).click();
  await toast(olha, 'Ви в черзі');
  await expect(olha.getByText('Ви наступні')).toBeVisible();
});

test('another student picks labs and sees live changes', async () => {
  await tab(pavlo, 'Черга');
  await pavlo.getByRole('button', { name: /Основи веброзробки/ }).click();
  await pavlo.getByRole('button', { name: 'Обрати інші роботи' }).click();
  await pavlo.getByText('ЛР 2', { exact: true }).click();
  await pavlo.getByText('30', { exact: true }).click();
  await pavlo.getByRole('dialog').getByRole('button', { name: 'Записатися' }).click();
  await expect(pavlo.getByText('Перед вами 1 студент')).toBeVisible();
  await expect(olha.getByRole('button', { name: /Мельник/ }).or(olha.getByText('Мельник Павло'))).toBeVisible();
  await capture(pavlo, 'queue-dark');
});

test('students swap places', async () => {
  await pavlo.getByRole('button', { name: 'Обмін місцями' }).click();
  await pavlo.getByRole('button', { name: '1. Коваль Ольга' }).click();
  await toast(pavlo, 'Пропозицію надіслано');
  await tab(olha, 'Головна');
  await olha.getByRole('button', { name: 'Обмінятися' }).click();
  await toast(olha, 'Місцями обмінялися');
  await expect(pavlo.getByText('Ви наступні')).toBeVisible();
});

test('the coordinator calls a student who submits the work', async () => {
  await tab(boss, 'Черга');
  await boss.getByRole('button', { name: /Основи веброзробки/ }).click();
  await boss.getByRole('button', { name: 'Керувати' }).click();
  await capture(boss, 'controls');
  await boss.getByRole('button', { name: 'Викликати наступного' }).click();
  await toast(boss, 'Студента викликано');
  await boss.getByRole('button', { name: 'Закрити', exact: true }).click();
  await expect(pavlo.getByText('Ваша черга. Підходьте до викладача.', { exact: false })).toBeVisible();
  await capture(pavlo, 'called-dark');
  await pavlo.getByRole('button', { name: 'Готовий здавати' }).click();
  await expect(pavlo.getByText('Ви здаєте роботу.', { exact: false })).toBeVisible();
  await pavlo.getByRole('button', { name: 'Роботу здано' }).click();
  await pavlo.getByRole('checkbox', { name: 'Лабораторна 2' }).uncheck();
  await pavlo.getByRole('button', { name: 'Зарахувати' }).click();
  await toast(pavlo, 'Зараховано');
  await tab(pavlo, 'Головна');
  await expect(pavlo.getByText('Лабораторна 1: здано')).toHaveCount(1);
});

test('home shows the ticket, lessons and labs', async () => {
  await tab(olha, 'Головна');
  await expect(olha.getByText('Місце')).toBeVisible();
  await capture(olha, 'home');
  await olha.getByRole('button', { name: 'Весь тиждень' }).click();
  await expect(olha.getByRole('heading', { name: 'Розклад' })).toBeVisible();
  await olha.goBack();
  await expect(olha.getByRole('heading', { name: 'Вітаємо, Ольга' })).toBeVisible();
});

test('grades are personal and rounded once', async () => {
  await tab(olha, 'Журнал');
  await olha.getByRole('button', { name: /Основи веброзробки/ }).click();
  const add = async (number: number, grade: string) => {
    await olha.getByRole('button', { name: new RegExp(`${number}: оцінки немає`) }).first().click();
    await olha.getByRole('dialog').getByRole('button', { name: grade, exact: true }).click();
    await expect(olha.getByRole('dialog')).toHaveCount(0);
  };
  await add(1, '4');
  await add(2, '5');
  await expect(olha.getByText('4,50')).toBeVisible();
  await capture(olha, 'journal');
  await olha.reload();
  await expect(olha.getByText('4,50')).toBeVisible();
  await tab(pavlo, 'Журнал');
  await pavlo.getByRole('button', { name: /Основи веброзробки/ }).click();
  await expect(pavlo.getByText('4,50')).toHaveCount(0);
});

test('profile settings survive a reload', async () => {
  await tab(olha, 'Профіль');
  await olha.getByText('Нездані лабораторні').click();
  await toast(olha, 'Збережено');
  await olha.reload();
  await expect(olha.getByRole('switch', { name: /Нездані лабораторні/ })).toBeChecked();
  await capture(olha, 'profile');
});

test('management is closed to students', async ({ browser }) => {
  const student = await open(browser, 7, 'admin');
  await expect(student.getByText('Цей розділ доступний лише координаторам групи.')).toBeVisible();
  await tab(boss, 'Профіль');
  await boss.getByRole('button', { name: /Керування групою/ }).click();
  await boss.getByRole('button', { name: 'Мельник Павло' }).click();
  await boss.getByRole('button', { name: 'На день' }).click();
  await toast(boss, 'Доступ обмежено');
  await pavlo.reload();
  await expect(pavlo.getByText(/Доступ обмежено до/)).toBeVisible();
});

test('the coordinator changes the timetable', async () => {
  const date = new Date();
  date.setDate(date.getDate() + ((8 - date.getDay()) % 7 || 7)); // Найближчий понеділок після сьогодні.
  const monday = [date.getFullYear(), date.getMonth() + 1, date.getDate()].map((part) => String(part).padStart(2, '0')).join('-');
  await boss.goto('/app/schedule');
  await boss.getByRole('button', { name: 'Редагувати' }).click();
  await boss.getByLabel('День').fill(monday);
  await boss.getByRole('button', { name: /Бази даних/ }).click();
  await boss.getByRole('button', { name: 'Скасувати 2 пару' }).click();
  await toast(boss, 'Пару скасовано');
  await expect(boss.getByText('Скасовано: Бази даних')).toBeVisible();
  await boss.getByRole('button', { name: 'Додати', exact: true }).click();
  await boss.getByLabel('Предмет').fill('Екзамен: Чисельні методи');
  await boss.getByLabel('Початок').fill('09:15');
  await boss.getByRole('button', { name: 'Зберегти' }).click();
  await toast(boss, 'Заміну збережено');
  await expect(boss.getByText('о 09:15')).toBeVisible();
  await boss.getByRole('button', { name: 'Повідомити групу' }).click();
  await toast(boss, 'Групу повідомлено');
  await capture(boss, 'replacements');

  await boss.getByText('Постійний').click();
  await boss.getByRole('button', { name: '4 Немає пари' }).first().click();
  await boss.getByLabel('Предмет').fill('Фізика');
  await boss.getByLabel('Викладач').fill('Умовний Є.С.');
  await boss.getByLabel('Аудиторія').fill('310');
  await expect(boss.getByRole('switch', { name: /Змінити обидва тижні/ })).toBeChecked();
  await capture(boss, 'timetable');
  await boss.getByRole('button', { name: 'Зберегти' }).click();
  await toast(boss, 'Розклад змінено');
  await expect(boss.getByRole('button', { name: '4 Фізика' })).toHaveCount(1);

  await boss.getByText('Суботи').click();
  await boss.getByRole('button', { name: /Вихідний/ }).nth(1).click();
  await boss.getByRole('dialog').getByText('Пн').click();
  await capture(boss, 'saturday');
  await boss.getByRole('button', { name: 'Зробити робочою' }).click();
  await toast(boss, 'Суботу збережено');

  await olha.goto('/app/schedule');
  await expect(olha.getByRole('button', { name: 'Редагувати' })).toHaveCount(0);
  await olha.getByText('Наступний').click();
  await expect(olha.getByText('Екзамен: Чисельні методи')).toBeVisible();
  await expect(olha.getByText('Фізика').first()).toBeVisible();
  await expect(olha.getByText('Скасовано')).toBeVisible();
  await olha.goto('/app/schedule/edit');
  await expect(olha.getByText('Цей розділ доступний лише координаторам групи.')).toBeVisible();
});

test('the owner checks and publishes a recognized table', async () => {
  await boss.goto('/app/schedule/edit');
  await boss.getByRole('button', { name: /Канал: 1 заміна/ }).click();
  await boss.getByRole('button', { name: /Бази даних/ }).click();
  await boss.getByLabel('Аудиторія').fill('305');
  await boss.getByRole('button', { name: 'Зберегти', exact: true }).click();
  await toast(boss, 'Заміну збережено');
  await expect(boss.getByText('3 пара, Умовний Є.С., 305')).toBeVisible();
  await expect(boss.getByRole('dialog')).toHaveCount(0);
  await capture(boss, 'import');
  const date = await boss.getByLabel('Дата таблиці').inputValue();
  await boss.getByRole('button', { name: 'Опублікувати', exact: true }).click();
  await boss.getByRole('button', { name: 'Опублікувати й повідомити' }).click();
  await toast(boss, 'Заміни опубліковано');
  await expect(boss.getByText('Розпізнані заміни')).toHaveCount(0);
  await boss.getByLabel('День').fill(date);
  await expect(boss.getByText('3 пара, Умовний Є.С., 305')).toBeVisible();
});

test('a student leaves the queue', async () => {
  await tab(olha, 'Черга');
  await olha.getByRole('button', { name: /Основи веброзробки/ }).click();
  await olha.getByRole('button', { name: 'Вийти', exact: true }).click();
  await olha.getByRole('button', { name: 'Вийти з черги' }).click();
  await toast(olha, 'Ви вийшли з черги');
  await expect(olha.getByRole('button', { name: /Записатися/ })).toBeVisible();
});

test('a consultation starts at the planned time and places can be chosen', async () => {
  await tab(boss, 'Черга');
  await boss.getByRole('button', { name: 'Створити' }).click();
  await boss.getByRole('button', { name: 'Чисельні методи' }).click();
  await boss.getByRole('button', { name: 'На консультації' }).click();
  await boss.getByRole('button', { name: 'Керувати' }).click();
  await boss.getByRole('button', { name: 'Призначити час початку' }).click();
  const start = new Date(Date.now() + 3 * 24 * 3600_000);
  const pad = (part: number) => String(part).padStart(2, '0');
  await boss.getByLabel('Початок консультації').fill(`${start.getFullYear()}-${pad(start.getMonth() + 1)}-${pad(start.getDate())}T14:30`);
  await capture(boss, 'consultation');
  await boss.getByRole('button', { name: 'Призначити', exact: true }).click();
  await toast(boss, 'Час призначено');
  await expect(boss.getByText(/Початок .* о 14:30, 90 хв/)).toBeVisible();
  await tab(olha, 'Черга');
  await olha.getByRole('button', { name: /Чисельні методи/ }).click();
  await expect(olha.getByText(/Початок .* о 14:30, 90 хв/)).toBeVisible();
  await olha.getByRole('button', { name: 'Обрати місце' }).click();
  await olha.getByRole('dialog').getByRole('button', { name: '3', exact: true }).click();
  await toast(olha, 'Ви в черзі');
  await expect(olha.getByText('Коваль Ольга (ви)')).toBeVisible();
  await expect(olha.getByRole('dialog')).toHaveCount(0);
  await capture(olha, 'place');
});

test('a proposed subject is approved, used and archived', async () => {
  await tab(olha, 'Черга');
  await olha.getByRole('button', { name: 'Створити' }).click();
  await olha.getByRole('button', { name: 'Немає предмета?' }).click();
  await olha.getByLabel('Назва предмета').fill('Комп’ютерна графіка');
  await olha.getByLabel('Викладач').fill('Вигаданий А.Б.');
  await olha.getByRole('button', { name: 'Запропонувати' }).click();
  await toast(olha, 'Пропозицію надіслано');
  await boss.goto('/app/admin');
  await boss.getByText('Предмети', { exact: true }).click();
  await expect(boss.getByText('Комп’ютерна графіка: Вигаданий А.Б.')).toBeVisible();
  await capture(boss, 'subjects');
  await boss.getByRole('button', { name: 'Прийняти' }).click();
  await toast(boss, 'Додано');
  await boss.locator('section', { hasText: 'Комп’ютерна графіка' }).getByRole('button', { name: 'Налаштувати' }).click();
  await boss.getByLabel('Новий викладач').fill('Зразковий Д.С.');
  await boss.getByRole('button', { name: 'Додати викладача' }).click();
  await toast(boss, 'Викладача додано');
  await capture(boss, 'subject');
  await boss.getByRole('button', { name: 'Перенести в архів' }).click();
  await boss.getByRole('button', { name: 'Перенести', exact: true }).click();
  await toast(boss, 'Предмет в архіві');
  await expect(boss.getByText('В архіві: нових черг немає')).toBeVisible();
  await olha.reload();
  await olha.getByRole('button', { name: 'Створити' }).click();
  await expect(olha.getByRole('dialog').getByRole('button', { name: 'Бази даних' })).toBeVisible();
  await expect(olha.getByRole('dialog').getByRole('button', { name: 'Комп’ютерна графіка' })).toHaveCount(0);
});

test('the coordinator enters how many lessons are left', async () => {
  await boss.goto('/app/schedule');
  await boss.getByRole('button', { name: /Чисельні методи Не вказано/ }).click();
  await boss.getByLabel('Скільки пар ще буде').fill('3');
  await boss.getByRole('button', { name: 'Зберегти' }).click();
  await toast(boss, 'Збережено');
  await expect(boss.getByText(/3 пари, остання/)).toBeVisible();
  await boss.getByText(/3 пари, остання/).scrollIntoViewIfNeeded();
  await capture(boss, 'remaining');
  await olha.goto('/app/schedule');
  await expect(olha.getByText(/3 пари, остання/)).toBeVisible();
});

test('a poll is created, answered and closed', async () => {
  await boss.goto('/app/polls');
  await boss.getByRole('button', { name: 'Створити' }).click();
  await boss.getByLabel('Питання').fill('Коли зручна консультація?');
  await boss.getByLabel('Варіанти').fill('Понеділок\nСереда\nП’ятниця');
  await capture(boss, 'poll-form');
  await boss.getByRole('button', { name: 'Надіслати' }).click();
  await toast(boss, 'Опитування надіслано');
  await olha.goto('/app/');
  await olha.getByRole('button', { name: 'Середа' }).click();
  await toast(olha, 'Голос прийнято');
  await olha.goto('/app/polls');
  await expect(olha.getByRole('button', { name: /Середа 100%/ })).toHaveAttribute('aria-pressed', 'true');
  await capture(olha, 'poll');
  await boss.getByRole('button', { name: 'Закрити опитування' }).click();
  await boss.getByRole('button', { name: 'Закрити', exact: true }).last().click();
  await toast(boss, 'Опитування закрито');
  await expect(boss.getByText('1 голос, анонімне, закрито')).toBeVisible();
});

test('the timetable is replaced with a file', async () => {
  await boss.goto('/app/schedule/edit');
  await boss.getByText('Постійний', { exact: true }).click();
  const upload = (content: string) => boss.getByLabel('Замінити розклад файлом').setInputFiles({ name: 'schedule.json', mimeType: 'application/json', buffer: Buffer.from(content) });
  await upload('[]');
  await toast(boss, 'Це не файл розкладу');
  await upload('{"monday":[{"pair":1,"subject":"Предмет із файлу","teacher":"Макетний В.С.","room":"301"}]}');
  await boss.getByRole('button', { name: 'Замінити', exact: true }).click();
  await toast(boss, 'Розклад замінено');
  await expect(boss.getByText('Предмет із файлу')).toBeVisible();
  await expect(boss.getByText('Немає пари').first()).toBeVisible();
  await boss.getByRole('heading', { name: 'Файл розкладу' }).scrollIntoViewIfNeeded();
  await capture(boss, 'timetable-file');
});

test('the owner writes to the group', async () => {
  await boss.goto('/app/admin');
  await boss.getByLabel('Текст').fill('Збори о 15:00');
  await boss.getByRole('button', { name: 'Надіслати', exact: true }).click();
  await boss.getByRole('button', { name: 'Надіслати всім' }).click();
  await toast(boss, 'Повідомлення надіслано');
  await boss.getByRole('heading', { name: 'Технічні роботи' }).scrollIntoViewIfNeeded();
  await capture(boss, 'owner');
});

test('a browser outside Telegram uses its own login', async ({ browser }) => {
  const page = await open(browser, 7);
  await expect(page.getByRole('navigation')).toBeVisible();
  await withoutTelegram(page);
  await page.goto('/app/profile');
  await page.getByRole('button', { name: 'Вийти' }).click();
  await expect(page.getByText('Відкрийте застосунок із меню бота')).toBeVisible();
  await page.route('**/api/auth', (route) => route.fulfill({ json: { csrf: '', browserLogin: true } }));
  await page.goto('/app/?login=cancelled');
  await expect(page.getByText('Вхід скасовано.')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Увійти через Telegram' })).toHaveAttribute('href', '/auth/telegram/start');
  await capture(page, 'login');
  await page.context().close();
});

test('errors and lost connection can be retried', async ({ browser }) => {
  const stranger = await open(browser, 9, '', { data: '' });
  await expect(stranger.getByRole('alert')).toContainText('меню бота');
  await tab(olha, 'Черга');
  await expect(olha.getByRole('button', { name: /Чисельні методи/ })).toBeVisible();
  await tab(olha, 'Головна');
  await olha.context().setOffline(true);
  await tab(olha, 'Черга');
  await expect(olha.getByText('Не вдалося оновити.', { exact: false })).toBeVisible();
  await olha.context().setOffline(false);
  await tab(olha, 'Головна');
  await tab(olha, 'Черга');
  await expect(olha.getByText('Не вдалося оновити.', { exact: false })).toHaveCount(0);
  problems.splice(0, problems.length, ...problems.filter((text) => !text.includes('ERR_INTERNET_DISCONNECTED')));
});

test('small screens and large text do not overflow', async () => {
  for (const width of [320, 390, 768]) {
    await olha.setViewportSize({ width, height: 740 });
    for (const path of ['', 'queues', 'journal', 'profile', 'schedule']) {
      await olha.goto(`/app/${path}`);
      await olha.getByRole('heading', { level: 1 }).waitFor();
      await expect(olha.getByRole('status', { name: 'Завантаження' })).toHaveCount(0);
      const overflow = await olha.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      expect(overflow, `${path} at ${width}px`).toBeLessThanOrEqual(0);
    }
  }
  await boss.setViewportSize({ width: 320, height: 740 });
  await boss.goto('/app/schedule/edit');
  for (const section of ['Заміни', 'Постійний', 'Суботи']) {
    await boss.locator('label', { hasText: section }).click();
    await expect(boss.getByRole('status', { name: 'Завантаження' })).toHaveCount(0);
    expect(await boss.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), section).toBeLessThanOrEqual(0);
  }
});

/** Проходить інструкцію до кінця: кожен крок має щось обводити, а текст — не закривати обведене. */
async function walk(page: Page, name: string) {
  await page.getByRole('button', { name: 'Показати' }).click();
  const total = Number((await page.getByText(/^1 з \d+$/).innerText()).split(' ').at(-1));
  for (let step = 1; step <= total; step++) {
    await page.getByText(`${step} з ${total}`, { exact: true }).waitFor();
    const spot = page.locator('[data-spot]');
    await expect(spot, `step ${step}`).toBeVisible();
    await expect(page.getByRole('status', { name: 'Завантаження' })).toHaveCount(0);
    await expect(async () => {
      const area = await spot.boundingBox();
      const panel = await page.locator('dialog[open] > [tabindex]').boundingBox();
      if (!area || !panel) throw new Error('nothing is highlighted');
      expect(area.height, `step ${step}`).toBeGreaterThan(40);
      expect(area.y).toBeGreaterThanOrEqual(0);
      expect(area.y + area.height <= panel.y || panel.y + panel.height <= area.y, `step ${step} is covered`).toBe(true);
    }).toPass({ timeout: 5000 });
    await page.waitForTimeout(250); // Рамка плавно переходить на нове місце.
    await capture(page, `${name}-${step}`);
    await page.getByRole('button', { name: step === total ? 'Готово' : 'Далі' }).click();
  }
  await expect(page.getByRole('dialog')).toHaveCount(0);
  return total;
}

test('a new student is guided through every section once', async ({ browser }) => {
  const page = await open(browser, 10, '', { tour: true });
  await register(page, 'Новенька Ірина');
  const changes: string[] = [];
  page.on('request', (request) => request.method() !== 'GET' && changes.push(request.url()));
  await expect(page.getByRole('heading', { name: 'Показати, що тут і як?' })).toBeVisible();
  await capture(page, 'tour-intro');
  await walk(page, 'tour');
  expect(changes).toEqual([]);
  await expect(page.getByRole('heading', { name: 'Вітаємо, Ірина' })).toBeVisible();
  await page.reload();
  await expect(page.getByRole('heading', { name: 'Вітаємо, Ірина' })).toBeVisible();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await tab(page, 'Профіль');
  await page.getByRole('button', { name: 'Як користуватися застосунком' }).click();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.getByRole('heading', { name: 'Профіль' })).toBeVisible();
  await page.context().close();
});

test('the owner also sees how to manage the group on a small screen', async ({ browser }) => {
  const page = await open(browser, owner, '', { tour: true, dark: true });
  await page.setViewportSize({ width: 320, height: 568 });
  expect(await walk(page, 'tour-owner')).toBeGreaterThan(20);
  await page.context().close();
});
