import { useCallback, useState } from 'react';
import { api, read, type Schema } from '../api/client';
import { loadChangedDays, loadImports } from '../api/requests';
import { Dialog, Empty, Field, LinkButton, Loaded, Row, Section, Sheet } from '../components/ui';
import { useAction } from '../hooks/useAction';
import { useResource } from '../hooks/useResource';
import { formatDate, isoDate, plural } from '../utils/format';
import { cancelledSubject } from '../utils/timetable';
import { ImportList, ImportReview } from './ImportReview';
import { newReplacement, ReplacementForm, replacementNote, type Editing } from './ReplacementForm';
import { AnnounceButton } from './ScheduleEditPage';
import { LessonRow } from './SchedulePage';

type Replacement = Schema['Replacement'];

export function ReplacementsEditor() {
  const [date, setDate] = useState(isoDate);
  const days = useResource('changed-days', loadChangedDays);
  const imports = useResource('imports', loadImports);
  const [opened, setOpened] = useState<string>();
  const draft = imports.data?.drafts.find((item) => item.id === opened);
  if (draft) {
    return <ImportReview key={draft.id} draft={draft} reload={imports.reload} onClose={() => setOpened(undefined)} />;
  }
  return (
    <>
      <ImportList resource={imports} onOpen={setOpened} />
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
  const { busy, run } = useAction();
  const add = (value: Partial<Replacement>) => setEditing(newReplacement(value));
  return (
    <Loaded resource={day}>
      {(data) => {
        const save = async (replacements: Replacement[], done: string) => {
          const body = { revision: data.revision, replacements };
          const saved = await run(async () => day.set(await read(api.PUT('/api/admin/replacements/{date}', { params: { path: { date } }, body }))), done);
          if (saved) {
            setEditing(undefined);
            void onSaved();
          } else void day.reload(); // Найчастіша причина відмови — день уже змінив інший координатор.
        };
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
                      note={replacementNote(item)}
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
              {editing && <ReplacementForm editing={editing} list={data.replacements} busy={busy} onSave={(list, done) => void save(list, done)} />}
            </Dialog>
          </>
        );
      }}
    </Loaded>
  );
}
