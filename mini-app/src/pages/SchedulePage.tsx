import { useCallback, useState } from 'react';
import type { Schema } from '../api/client';
import { loadWeek } from '../api/requests';
import { Button, Choice, Empty, Loaded, Page, Row, Section, Sheet } from '../components/ui';
import { useSession } from '../hooks/profile';
import { navigate } from '../hooks/router';
import { useResource } from '../hooks/useResource';
import { formatDate } from '../utils/format';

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
      <Choice label="Тиждень" value={week} onChange={setWeek} options={[{ value: 0, label: 'Цей тиждень' }, { value: 1, label: 'Наступний' }]} />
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
    </Page>
  );
}
