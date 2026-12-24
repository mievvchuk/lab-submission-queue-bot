import { useCallback, useState } from 'react';
import { api, read, type Schema } from '../api/client';
import { loadRemaining, loadWeek } from '../api/requests';
import { Button, Choice, Dialog, Empty, Field, Loaded, Page, Row, Section, Sheet } from '../components/ui';
import { useSession } from '../hooks/profile';
import { navigate } from '../hooks/router';
import { useAction } from '../hooks/useAction';
import { useResource } from '../hooks/useResource';
import { formatDate, formatRemaining } from '../utils/format';

export function LessonRow({ lesson, onClick }: { lesson: Schema['Lesson']; onClick?: () => void }) {
  const place = [lesson.room, lesson.teacher].filter(Boolean).join(', ');
  return (
    <Row
      title={<span className={lesson.cancelled ? 'line-through' : ''}>{lesson.subject}</span>}
      note={lesson.cancelled ? 'Скасовано' : [lesson.replacement && 'Заміна', place, lesson.note].filter(Boolean).join('. ')}
      end={<span className="self-start text-sm font-semibold whitespace-nowrap tabular-nums">{lesson.start}</span>}
      onClick={onClick}
    />
  );
}

export function SchedulePage() {
  const { profile } = useSession();
  const [week, setWeek] = useState(0);
  const load = useCallback(() => loadWeek(week), [week]);
  const days = useResource(`week:${week}`, load);
  return (
    <Page
      title="Розклад"
      back=""
      action={
        profile.admin && (
          <Button tone="plain" onClick={() => navigate('schedule/edit')}>
            Редагувати
          </Button>
        )
      }
    >
      <div data-tour="week">
        <Choice label="Тиждень" value={week} onChange={setWeek} options={[{ value: 0, label: 'Цей тиждень' }, { value: 1, label: 'Наступний' }]} />
      </div>
      <Loaded resource={days}>
        {(list) =>
          list.map((day) => (
            <Section key={day.date} title={`${day.name}, ${formatDate(day.date)}`} action={day.today && <span className="font-semibold text-ink">Сьогодні</span>}>
              {day.instead && <p className="mb-2 text-sm text-muted">За розкладом: {day.instead.toLowerCase()}</p>}
              {day.lessons.length ? (
                <Sheet>
                  {day.lessons.map((lesson, index) => (
                    <LessonRow key={index} lesson={lesson} />
                  ))}
                </Sheet>
              ) : (
                <Empty>Пар немає.</Empty>
              )}
            </Section>
          ))
        }
      </Loaded>
      <RemainingLessons admin={profile.admin} />
    </Page>
  );
}

/** Координатор вводить число один раз, а далі воно зменшується за розкладом. */
function RemainingLessons({ admin }: { admin: boolean }) {
  const remaining = useResource('remaining', loadRemaining);
  const [chosen, setChosen] = useState<Schema['Remaining']>();
  const [count, setCount] = useState('');
  const { busy, run } = useAction();
  const rows = remaining.data?.filter((item) => admin || item.count !== null) ?? [];
  if (rows.length === 0) return null;
  const save = async (value: number | null) => {
    if (!chosen) return;
    const act = async () => {
      await read(
        api.PUT('/api/admin/remaining', {
          body: { subject: chosen.subject, count: value },
        }),
      );
      await remaining.reload();
    };
    if (await run(act, 'Збережено')) setChosen(undefined);
  };
  return (
    <Section title="Скільки пар лишилося">
      <Sheet>
        {rows.map((item) => (
          <Row
            key={item.subject}
            title={item.subject}
            note={formatRemaining(item.count, item.lastDate)}
            onClick={
              admin
                ? () => {
                    setCount(item.count ? String(item.count) : '');
                    setChosen(item);
                  }
                : undefined
            }
          />
        ))}
      </Sheet>
      <Dialog title={chosen?.subject ?? ''} open={chosen !== undefined} onClose={() => setChosen(undefined)}>
        <form
          onSubmit={(event) => {
            event.preventDefault();
            void save(Number(count));
          }}
        >
          <Field label="Скільки пар ще буде" value={count} onChange={setCount} inputMode="numeric" hint="Рахуємо від цієї миті. Скасовані пари та екзамени не враховуються." />
          <Button type="submit" className="w-full" disabled={busy || !/^[1-9]\d{0,2}$/.test(count)}>
            Зберегти
          </Button>
          {chosen?.count !== null && (
            <Button tone="plain" className="mt-2 w-full" disabled={busy} onClick={() => void save(null)}>
              Не рахувати
            </Button>
          )}
        </form>
      </Dialog>
    </Section>
  );
}
