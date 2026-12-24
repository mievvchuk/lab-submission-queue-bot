import type { Schema } from '../api/client';

export const pairs = [1, 2, 3, 4, 5];

export const days: { value: Schema['BaseLesson']['day']; label: string; short: string }[] = [
  { value: 'monday', label: 'Понеділок', short: 'Пн' },
  { value: 'tuesday', label: 'Вівторок', short: 'Вт' },
  { value: 'wednesday', label: 'Середа', short: 'Ср' },
  { value: 'thursday', label: 'Четвер', short: 'Чт' },
  { value: 'friday', label: 'П’ятниця', short: 'Пт' },
  { value: 'saturday', label: 'Субота', short: 'Сб' },
];

/** Так скасовану пару записують і сервер, і попередня версія. */
export const cancelledSubject = 'Немає пари';

export const isExam = (subject: string) => /(^|[^\p{L}])(екзамен|іспит|екз)($|[^\p{L}])/iu.test(subject);

/** Повертає всі заміни дня після зміни однієї: null вилучає її, а без index додається нова. */
export function withReplacement(list: Schema['Replacement'][], index: number | undefined, value: Schema['Replacement'] | null) {
  const rest = list.filter((_, position) => position !== index);
  return value ? [...rest, value] : rest;
}

type Lesson = Schema['BaseLesson'];

export const slotLessons = (lessons: Lesson[], day: string, week: string, pair: number) =>
  lessons.filter((lesson) => lesson.day === day && lesson.week === week && lesson.pair === pair);

/** Чи однакові пари цього місця в чисельнику та знаменнику: тоді їх зазвичай змінюють разом. */
export function sameInBothWeeks(lessons: Lesson[], day: string, pair: number) {
  const content = (week: string) => JSON.stringify(slotLessons(lessons, day, week, pair).map(({ subject, note, teachers }) => [subject, note, teachers.map(({ name, room }) => [name, room])]));
  return content('numerator') === content('denominator');
}
