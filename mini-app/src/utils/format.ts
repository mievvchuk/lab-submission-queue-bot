const time = new Intl.DateTimeFormat('uk', { hour: '2-digit', minute: '2-digit' });
const day = new Intl.DateTimeFormat('uk', { day: 'numeric', month: 'long' });

export const formatTime = (value: string) => time.format(new Date(value));
export const formatDate = (value: string) => day.format(new Date(value));

/** Українська форма слова після числа: 1 студент, 2 студенти, 5 студентів. */
export function plural(count: number, one: string, few: string, many: string) {
  const tens = count % 100;
  const units = count % 10;
  if (tens >= 11 && tens <= 14) return `${count} ${many}`;
  if (units === 1) return `${count} ${one}`;
  if (units >= 2 && units <= 4) return `${count} ${few}`;
  return `${count} ${many}`;
}

export const formatLabs = (labs: number[]) => (labs.length ? `ЛР ${labs.join(', ')}` : 'Без переліку робіт');

export const formatGrade = (grade: number | null) => (grade === null ? '—' : String(grade));

export const formatAverage = (average: number | null) =>
  average === null ? '—' : average.toLocaleString('uk', { minimumFractionDigits: 2, maximumFractionDigits: 2 });

/** Сьогоднішня дата користувача у вигляді РРРР-ММ-ДД, як у полі вибору дати. */
export function isoDate(date = new Date()) {
  const pad = (value: number) => String(value).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

/** «5 пар, остання 11 січня». Нуль означає, що предмет завершено. */
export function formatRemaining(count: number | null, lastDate: string) {
  if (count === null) return 'Не вказано';
  if (count === 0) return 'Завершено';
  return plural(count, 'пара', 'пари', 'пар') + (lastDate && `, остання ${formatDate(lastDate)}`);
}
