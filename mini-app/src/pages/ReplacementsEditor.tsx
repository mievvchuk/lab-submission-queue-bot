import { useCallback, useState } from 'react';
import { api, read, type Schema } from '../api/client';
import { loadChangedDays } from '../api/requests';
import { Button, Dialog, Empty, Field, LinkButton, Loaded, Row, Section, Sheet } from '../components/ui';
import { useAction } from '../hooks/useAction';
import { useResource, type Resource } from '../hooks/useResource';
import { formatDate, isoDate, plural } from '../utils/format';
import { cancelledSubject, isExam, pairs, withReplacement } from '../utils/timetable';
import { AnnounceButton } from './ScheduleEditPage';
import { LessonRow } from './SchedulePage';

type Changes = Schema['ScheduleChanges'];
type Replacement = Schema['Replacement'];

/** Заміна, відкрита у формі. index undefined — нова. */
interface Editing {
  index?: number;
  value: Replacement;
}

export function ReplacementsEditor() {
  const [date, setDate] = useState(isoDate);
  const days = useResource('changed-days', loadChangedDays);
  return (
    <>
      <Field label="День" type="date" value={date} onChange={setDate} />
      {date && <DayChanges key={date} date={date} onSaved={days.reload} />}
      <Section title="Дні із замінами">
        <Loaded resource={days}>
          {(list) =>
            list.length ? (
              <Sheet>
                {list.map((day) => (
                  <Row key={day.date} title={formatDate(day.date)} note={plural(day.count, 'заміна', 'заміни', 'замін')} onClick={() => setDate(day.date)} />
                ))}
              </Sheet>
            ) : (
              <Empty>Замін ще немає.</Empty>
            )
          }
        </Loaded>
      </Section>
    </>
  );
}

function changeTitle(item: Replacement, planned: Schema['Lesson'][]) {
  if (item.subject !== cancelledSubject) return item.subject;
  const subjects = planned.filter((lesson) => lesson.pair === item.pair).map((lesson) => lesson.subject);
  return subjects.length ? `Скасовано: ${subjects.join(' / ')}` : item.subject;
}

function DayChanges({ date, onSaved }: { date: string; onSaved: () => Promise<void> }) {
  const load = useCallback(() => read(api.GET('/api/admin/replacements/{date}', { params: { path: { date } } })), [date]);
  const day = useResource(`changes:${date}`, load);
  const [editing, setEditing] = useState<Editing>();
  const add = (value: Partial<Replacement>) => setEditing({ value: { pair: 1, time: '', subject: '', teacher: '', room: '', note: '', ...value } });
  return (
    <Loaded resource={day}>
      {(data) => {
        const free = data.planned.filter((lesson) => !data.replacements.some((item) => item.pair === lesson.pair));
        return (
          <>
            <Section title="Заміни" action={<LinkButton onClick={() => add({})}>Додати</LinkButton>}>
              {data.replacements.length ? (
                <Sheet>
                  {data.replacements.map((item, index) => (
                    <Row
                      key={`${item.pair}:${item.subject}`}
                      title={changeTitle(item, data.planned)}
                      note={[item.time ? `о ${item.time}` : `${item.pair} пара`, item.teacher, item.room].filter(Boolean).join(', ')}
                      onClick={() => setEditing({ index, value: item })}
                    />
                  ))}
                </Sheet>
              ) : (
                <Empty>Цього дня все за розкладом.</Empty>
              )}
              <AnnounceButton date={date} />
              <p className="mt-2 text-sm text-muted">Розклад у застосунку оновлюється одразу, а повідомлення надходить лише після натискання.</p>
            </Section>
            {free.length > 0 && (
              <Section title="Пари за розкладом">
                <Sheet>
                  {free.map((lesson, index) => (
                    <LessonRow key={index} lesson={lesson} onClick={() => add({ pair: lesson.pair })} />
                  ))}
                </Sheet>
                <p className="mt-2 text-sm text-muted">Торкніться пари, щоб замінити або скасувати її.</p>
              </Section>
            )}
            <Dialog title={editing?.index === undefined ? 'Нова заміна' : 'Заміна'} open={editing !== undefined} onClose={() => setEditing(undefined)}>
              {editing && <ReplacementForm editing={editing} day={day} data={data} onSaved={onSaved} onClose={() => setEditing(undefined)} />}
            </Dialog>
          </>
        );
      }}
    </Loaded>
  );
}

interface FormProps {
  editing: Editing;
  day: Resource<Changes>;
  data: Changes;
  onSaved: () => Promise<void>;
  onClose: () => void;
}

function ReplacementForm({ editing: { index, value }, day, data, onSaved, onClose }: FormProps) {
  const [draft, setDraft] = useState(value);
  const { busy, run } = useAction();
  const exam = isExam(draft.subject);
  const update = (change: Partial<Replacement>) => setDraft({ ...draft, ...change });
  const save = async (replacement: Replacement | null, done: string) => {
    const body = { revision: data.revision, replacements: withReplacement(data.replacements, index, replacement) };
    const saved = await run(async () => day.set(await read(api.PUT('/api/admin/replacements/{date}', { params: { path: { date: data.date } }, body }))), done);
    if (saved) {
      onClose();
      void onSaved();
    } else void day.reload(); // Найчастіша причина відмови — день уже змінив інший координатор.
  };
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        void save(draft, 'Заміну збережено');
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
        <Button tone="danger" className="mt-2 w-full" disabled={busy} onClick={() => void save(null, 'Заміну прибрано')}>
          Прибрати заміну
        </Button>
      ) : (
        <Button
          tone="danger"
          className="mt-2 w-full"
          disabled={busy || exam}
          onClick={() => void save({ pair: draft.pair, time: '', subject: cancelledSubject, teacher: '', room: '', note: draft.note }, 'Пару скасовано')}
        >
          Скасувати {draft.pair} пару
        </Button>
      )}
    </form>
  );
}
