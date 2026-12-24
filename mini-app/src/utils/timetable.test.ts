import { expect, it } from 'vitest';
import type { Schema } from '../api/client';
import { isExam, sameInBothWeeks, withReplacement } from './timetable';

const change = (pair: number, subject: string): Schema['Replacement'] => ({ pair, subject, time: '', teacher: '', room: '', note: '' });
const lesson = (week: Schema['BaseLesson']['week'], subject: string): Schema['BaseLesson'] => ({ day: 'monday', week, pair: 1, subject, note: '', teachers: [] });

it('recognises exams by a whole word', () => {
  expect(['Екзамен: Бази даних', 'Бази даних (іспит)', 'екз. Алгебра'].every(isExam)).toBe(true);
  expect(isExam('Екзаменаційна робота')).toBe(false);
});

it('keeps the other changes of the day', () => {
  const list = [change(1, 'А'), change(2, 'Б')];
  expect(withReplacement(list, undefined, change(3, 'В'))).toHaveLength(3);
  expect(withReplacement(list, 0, change(4, 'Г')).map((item) => item.subject)).toEqual(['Б', 'Г']);
  expect(withReplacement(list, 1, null)).toEqual([list[0]]);
});

it('compares both weeks', () => {
  expect(sameInBothWeeks([lesson('numerator', 'А'), lesson('denominator', 'А')], 'monday', 1)).toBe(true);
  expect(sameInBothWeeks([lesson('numerator', 'А')], 'monday', 1)).toBe(false);
  expect(sameInBothWeeks([], 'monday', 1)).toBe(true);
});
