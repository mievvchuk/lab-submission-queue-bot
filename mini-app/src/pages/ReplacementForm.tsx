import { useState } from 'react';
import type { Schema } from '../api/client';
import { Button, Field } from '../components/ui';
import { cancelledSubject, isExam, pairs, withReplacement } from '../utils/timetable';

type Replacement = Schema['Replacement'];

/** Заміна, відкрита у формі. index undefined — нова. */
export interface Editing {
  index?: number;
  value: Replacement;
}

export const newReplacement = (value: Partial<Replacement> = {}): Editing => ({ value: { pair: 1, time: '', subject: '', teacher: '', room: '', note: '', ...value } });

export const replacementNote = (item: Replacement) => [item.time ? `о ${item.time}` : `${item.pair} пара`, item.teacher, item.room].filter(Boolean).join(', ');

interface FormProps {
  editing: Editing;
  list: Replacement[];
  busy: boolean;
  /** Отримує всі заміни дня: сервер зберігає їх разом. */
  onSave: (list: Replacement[], done: string) => void;
}

export function ReplacementForm({ editing: { index, value }, list, busy, onSave }: FormProps) {
  const [draft, setDraft] = useState(value);
  const exam = isExam(draft.subject);
  const update = (change: Partial<Replacement>) => setDraft({ ...draft, ...change });
  const save = (replacement: Replacement | null, done: string) => onSave(withReplacement(list, index, replacement), done);
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        save(draft, 'Заміну збережено');
      }}
    >
      <Field label="Предмет" value={draft.subject} onChange={(subject) => update({ subject })} hint="Для екзамену почніть зі слова «Екзамен», тоді можна вказати час." />
      {exam ? (
        <Field label="Початок" type="time" value={draft.time} onChange={(time) => update({ time })} />
      ) : (
        <label className="mb-4 block font-medium">
          Пара
          <select value={draft.pair} onChange={(event) => update({ pair: Number(event.target.value) })} className="mt-1 min-h-12 w-full rounded-xl border border-muted bg-sheet px-3 font-normal">
            {!pairs.includes(draft.pair) && <option value={draft.pair}>Оберіть пару</option>}
            {pairs.map((pair) => (
              <option key={pair} value={pair}>
                {pair} пара
              </option>
            ))}
          </select>
        </label>
      )}
      <Field label="Викладач" value={draft.teacher} onChange={(teacher) => update({ teacher })} hint={exam ? undefined : 'Порожнє поле — як у розкладі.'} />
      <Field label="Аудиторія" value={draft.room} onChange={(room) => update({ room })} />
      <Field label="Примітка" value={draft.note} onChange={(note) => update({ note })} />
      <Button type="submit" className="w-full" disabled={busy || !draft.subject.trim() || (exam ? !draft.time : !pairs.includes(draft.pair))}>
        Зберегти
      </Button>
      {index !== undefined ? (
        <Button tone="danger" className="mt-2 w-full" disabled={busy} onClick={() => save(null, 'Заміну прибрано')}>
          Прибрати заміну
        </Button>
      ) : (
        <Button
          tone="danger"
          className="mt-2 w-full"
          disabled={busy || exam}
          onClick={() => save({ pair: draft.pair, time: '', subject: cancelledSubject, teacher: '', room: '', note: draft.note }, 'Пару скасовано')}
        >
          Скасувати {draft.pair} пару
        </Button>
      )}
    </form>
  );
}
