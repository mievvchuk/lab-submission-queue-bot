import { describe, expect, it } from 'vitest';
import { formatAverage, formatGrade, formatLabs, plural } from './format';

describe('plural', () => {
  it.each([
    [0, '0 студентів'],
    [1, '1 студент'],
    [3, '3 студенти'],
    [5, '5 студентів'],
    [11, '11 студентів'],
    [21, '21 студент'],
    [112, '112 студентів'],
  ])('%i', (count, expected) => expect(plural(count, 'студент', 'студенти', 'студентів')).toBe(expected));
});

describe('grades', () => {
  it('shows a missing grade as a dash, not as zero', () => {
    expect(formatGrade(null)).toBe('—');
    expect(formatGrade(0)).toBe('0');
    expect(formatAverage(null)).toBe('—');
  });
  it('does not round the average up to the next grade', () => {
    expect(formatAverage(3.49)).toBe('3,49');
    expect(formatAverage(4.5)).toBe('4,50');
  });
});

it('names the chosen labs', () => {
  expect(formatLabs([1, 2])).toBe('ЛР 1, 2');
  expect(formatLabs([])).toBe('Без переліку робіт');
});
