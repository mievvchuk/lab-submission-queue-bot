import { useId, useState } from 'react';
import { api, ApiError, read, type Schema } from '../api/client';
import { loadTimetable } from '../api/requests';
import { Button, Choice, Confirm, Dialog, Field, FileButton, LinkButton, Loaded, Row, Section, Sheet, Toggle } from '../components/ui';
import { useAction } from '../hooks/useAction';
import { useResource, type Resource } from '../hooks/useResource';
import { days, pairs, sameInBothWeeks, slotLessons } from '../utils/timetable';

type Timetable = Schema['Timetable'];
type SlotLesson = Schema['SlotLesson'];
type Week = Schema['BaseLesson']['week'];
type Day = (typeof days)[number];

const emptyLesson: SlotLesson = { subject: '', note: '', teachers: [{ name: '', room: '' }] };

export function TimetableEditor() {
  const timetable = useResource('timetable', loadTimetable);
  const [week, setWeek] = useState<Week>('numerator');
  const [slot, setSlot] = useState<{ day: Day; pair: number }>();
  return (
    <>
      <Choice<Week>
        label="Тиждень"
        value={week}
        onChange={setWeek}
        options={[
          { value: 'numerator', label: 'Чисельник' },
          { value: 'denominator', label: 'Знаменник' },
        ]}
      />
      <Loaded resource={timetable}>
        {(data) => (
          <>
            {days.map((day) => (
              <Section key={day.value} title={day.label}>
                <Sheet>
                  {pairs.map((pair) => {
                    const lessons = slotLessons(data.lessons, day.value, week, pair);
                    return (
                      <Row
                        key={pair}
                        title={
                          <span className="flex gap-3">
                            <span className="w-4 shrink-0 font-bold text-muted tabular-nums">{pair}</span>
                            <span className={lessons.length ? '' : 'font-normal text-muted'}>{lessons.map((lesson) => lesson.subject).join(' / ') || 'Немає пари'}</span>
                          </span>
                        }
                        onClick={() => setSlot({ day, pair })}
                      />
                    );
                  })}
                </Sheet>
              </Section>
            ))}
            <TimetableFile revision={data.revision} timetable={timetable} />
            <Dialog title={slot ? `${slot.day.label}, ${slot.pair} пара` : ''} open={slot !== undefined} onClose={() => setSlot(undefined)}>
              {slot && <SlotForm {...slot} week={week} data={data} timetable={timetable} onClose={() => setSlot(undefined)} />}
            </Dialog>
          </>
        )}
      </Loaded>
    </>
  );
}

function TimetableFile({ revision, timetable }: { revision: string; timetable: Resource<Timetable> }) {
  const [days, setDays] = useState<Record<string, unknown>>();
  const { busy, run } = useAction();
  const open = (file: File | undefined) =>
    void run(async () => {
      if (!file) return;
      const content: unknown = await file.text().then(JSON.parse).catch(() => null);
      if (typeof content !== 'object' || content === null || Array.isArray(content)) throw new ApiError('Це не файл розкладу JSON.', 'invalid');
      setDays(content as Record<string, unknown>);
    });
  const save = async () => {
    if (!days) return;
    const done = await run(async () => timetable.set(await read(api.PUT('/api/admin/timetable/file', { body: { revision, days } }))), 'Розклад замінено');
    if (!done) void timetable.reload();
    setDays(undefined);
  };
  return (
    <Section title="Файл розкладу">
      <Button tone="plain" className="w-full" disabled={busy} onClick={() => void run(async () => void (await read(api.POST('/api/admin/timetable/file'))), 'Файл надіслано в чат із ботом')}>
        Отримати файл у чат
      </Button>
      <FileButton label="Замінити розклад файлом" accept="application/json,.json" disabled={busy} onSelect={([file]) => open(file)} />
      <Confirm
        title="Замінити весь розклад?"
        text="Усі пари обох тижнів зміняться на ті, що у файлі. Спершу отримайте чинний розклад файлом, щоб мати копію."
        action="Замінити"
        open={days !== undefined}
        busy={busy}
        onClose={() => setDays(undefined)}
        onConfirm={() => void save()}
      />
    </Section>
  );
}

interface SlotProps {
  day: Day;
  pair: number;
  week: Week;
  data: Timetable;
  timetable: Resource<Timetable>;
  onClose: () => void;
}

function SlotForm({ day, pair, week, data, timetable, onClose }: SlotProps) {
  const current = slotLessons(data.lessons, day.value, week, pair);
  const [lessons, setLessons] = useState<SlotLesson[]>(() =>
    current.length ? current.map(({ subject, note, teachers }) => ({ subject, note, teachers: teachers.length ? teachers : emptyLesson.teachers })) : [emptyLesson],
  );
  const [both, setBoth] = useState(() => sameInBothWeeks(data.lessons, day.value, pair));
  const { busy, run } = useAction();
  const subjects = useId();
  const change = (index: number, value: SlotLesson) => setLessons(lessons.map((lesson, position) => (position === index ? value : lesson)));
  const save = async (next: SlotLesson[], done: string) => {
    const body = {
      revision: data.revision,
      day: day.value,
      weeks: both ? (['numerator', 'denominator'] as Week[]) : [week],
      pair,
      lessons: next.map((lesson) => ({ ...lesson, teachers: lesson.teachers.filter((teacher) => teacher.name.trim() || teacher.room.trim()) })),
    };
    if (await run(async () => timetable.set(await read(api.PUT('/api/admin/timetable', { body }))), done)) onClose();
    else void timetable.reload();
  };
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        void save(lessons, 'Розклад змінено');
      }}
    >
      <datalist id={subjects}>
        {[...new Set(data.lessons.map((lesson) => lesson.subject))].map((subject) => (
          <option key={subject} value={subject} />
        ))}
      </datalist>
      {lessons.map((lesson, index) => (
        <fieldset key={index} className={index > 0 ? 'mb-4 border-t border-line pt-4' : ''}>
          {lessons.length > 1 && (
            <legend className="sr-only">
              Паралельна пара {index + 1}
            </legend>
          )}
          <LessonFields lesson={lesson} subjects={subjects} onChange={(value) => change(index, value)} />
          {lessons.length > 1 && <LinkButton onClick={() => setLessons(lessons.filter((_, position) => position !== index))}>Прибрати цю паралельну пару</LinkButton>}
        </fieldset>
      ))}
      {lessons.length < 4 && <LinkButton onClick={() => setLessons([...lessons, emptyLesson])}>Додати паралельну пару для підгрупи</LinkButton>}
      <div className="my-4">
        <Sheet>
          <Toggle label="Змінити обидва тижні" note="І чисельник, і знаменник" checked={both} onChange={setBoth} />
        </Sheet>
      </div>
      <Button type="submit" className="w-full" disabled={busy || lessons.some((lesson) => !lesson.subject.trim())}>
        Зберегти
      </Button>
      {current.length > 0 && (
        <Button tone="danger" className="mt-2 w-full" disabled={busy} onClick={() => void save([], 'Пару прибрано')}>
          Прибрати з розкладу
        </Button>
      )}
    </form>
  );
}

function LessonFields({ lesson, subjects, onChange }: { lesson: SlotLesson; subjects: string; onChange: (lesson: SlotLesson) => void }) {
  const { teachers } = lesson;
  const changeTeacher = (index: number, value: Partial<Schema['LessonTeacher']>) =>
    onChange({ ...lesson, teachers: teachers.map((teacher, position) => (position === index ? { ...teacher, ...value } : teacher)) });
  return (
    <>
      <Field label="Предмет" value={lesson.subject} onChange={(subject) => onChange({ ...lesson, subject })} list={subjects} />
      {teachers.map((teacher, index) => {
        const number = teachers.length > 1 ? ` ${index + 1}` : '';
        return (
          <div key={index} className="grid grid-cols-[1fr_7rem] gap-2">
            <Field label={`Викладач${number}`} value={teacher.name} onChange={(name) => changeTeacher(index, { name })} />
            <Field label={`Аудиторія${number}`} value={teacher.room} onChange={(room) => changeTeacher(index, { room })} />
          </div>
        );
      })}
      {teachers.length < 10 && (
        <div className="-mt-2 mb-3">
          <LinkButton onClick={() => onChange({ ...lesson, teachers: [...teachers, { name: '', room: '' }] })}>Додати викладача</LinkButton>
        </div>
      )}
      <Field label="Примітка" value={lesson.note} onChange={(note) => onChange({ ...lesson, note })} />
    </>
  );
}
