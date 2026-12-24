import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeAll, expect, it, vi } from 'vitest';
import type { Schema } from '../api/client';
import { useAction } from '../hooks/useAction';
import { PlanDialog } from './PlanDialog';
import { Ticket } from './Ticket';

beforeAll(() => {
  // jsdom не реалізує модальні вікна.
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
});
afterEach(cleanup);

const entry: Schema['QueueEntry'] = { id: 5, revision: 1, position: 3, name: 'Коваль Ольга', mine: true, status: 'waiting', statusLabel: 'Очікує', labs: [1], minutes: 40, wish: '' };
const queue: Schema['Queue'] = {
  id: 1, subjectId: 1, subject: 'Тестовий модуль', shortSubject: 'ТМ', teacher: 'Макетний В.С.', type: 'lesson', state: 'open', stateLabel: 'Запис відкрито',
  description: '', capacity: null, subgroup: 0, available: true, count: 3, mine: entry, ahead: 2, suggested: null, lesson: null,
  planned: null,
  freePlaces: [], entries: [entry],
  labs: [
    { number: 1, title: '', maxMinutes: 40, done: false },
    { number: 2, title: '', maxMinutes: 15, done: false },
    { number: 3, title: '', maxMinutes: 15, done: true },
  ],
};

it('shows the place and how many students are ahead', () => {
  const view = render(<Ticket queue={queue} />);
  expect(screen.getByText('3')).toBeTruthy();
  expect(screen.getByText('Перед вами 2 студенти')).toBeTruthy();
  view.rerender(<Ticket queue={{ ...queue, mine: { ...entry, status: 'called', statusLabel: 'Ваша черга' } }} />);
  expect(screen.getByText('Ваша черга')).toBeTruthy();
});

it('limits the time by the chosen labs and hides passed ones', () => {
  const save = vi.fn();
  render(<PlanDialog queue={queue} open busy={false} onSave={save} onClose={() => undefined} />);
  expect(screen.queryByLabelText('ЛР 3')).toBeNull();
  fireEvent.click(screen.getByLabelText('ЛР 1'));
  expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Зберегти' }).disabled).toBe(true);
  fireEvent.click(screen.getByLabelText('ЛР 2'));
  expect(screen.queryByLabelText('20')).toBeNull();
  fireEvent.click(screen.getByLabelText('10'));
  fireEvent.click(screen.getByRole('button', { name: 'Зберегти' }));
  expect(save).toHaveBeenCalledWith({ labs: [2], minutes: 10 });
});

it('ignores a second tap while a request is running', async () => {
  let finish: () => void = () => undefined;
  const act = vi.fn(() => new Promise<void>((resolve) => (finish = resolve)));
  function Probe() {
    const { busy, run } = useAction();
    return <button onClick={() => void run(act)}>{busy ? 'busy' : 'idle'}</button>;
  }
  render(<Probe />);
  fireEvent.click(screen.getByRole('button'));
  fireEvent.click(await screen.findByText('busy'));
  expect(act).toHaveBeenCalledTimes(1);
  finish();
  await waitFor(() => expect(screen.getByText('idle')).toBeTruthy());
});
