import { useState } from 'react';
import { api, read, type Schema } from '../api/client';
import { loadQueues, loadSubjects } from '../api/requests';
import { Button, Dialog, Empty, Loaded, Page, Row, Sheet } from '../components/ui';
import { useSession } from '../hooks/profile';
import { navigate } from '../hooks/router';
import { useAction } from '../hooks/useAction';
import { useLive } from '../hooks/useLive';
import { useResource } from '../hooks/useResource';
import { plural } from '../utils/format';

export function QueuesPage() {
  const { profile } = useSession();
  const queues = useResource('queues', loadQueues);
  const [creating, setCreating] = useState(false);
  useLive(queues.reload);
  return (
    <Page
      title="Черга"
      action={
        <Button tone="plain" onClick={() => setCreating(true)}>
          Створити
        </Button>
      }
    >
      {profile.subgroup === 0 && <p className="mb-3 rounded-xl bg-wash p-3">Оберіть підгрупу у профілі: деякі черги відкриті лише для однієї.</p>}
      <Loaded resource={queues}>
        {(list) =>
          list.length ? (
            <Sheet>
              {list.map((queue) => (
                <QueueRow key={queue.id} queue={queue} />
              ))}
            </Sheet>
          ) : (
            <Empty>Відкритих черг немає. Створіть чергу, щоб група могла записатися.</Empty>
          )
        }
      </Loaded>
      <Dialog title="Нова черга" open={creating} onClose={() => setCreating(false)}>
        <CreateQueue />
      </Dialog>
    </Page>
  );
}

function QueueRow({ queue }: { queue: Schema['Queue'] }) {
  const notes = [queue.teacher, queue.type === 'consultation' && 'консультація', !queue.available && `лише ${queue.subgroup} підгрупа`, queue.state !== 'open' && queue.stateLabel.toLowerCase()];
  return (
    <Row
      title={queue.subject}
      note={notes.filter(Boolean).join(', ')}
      onClick={() => navigate(`queues/${queue.id}`)}
      end={
        queue.mine ? (
          <span className="rounded-lg bg-wash px-2.5 py-1 font-bold text-ink tabular-nums">№{queue.mine.position}</span>
        ) : (
          <span className="text-sm text-muted">{plural(queue.count, 'студент', 'студенти', 'студентів')}</span>
        )
      }
    />
  );
}

/** Предмет → викладач → де здаєте. Зайві кроки пропускаються, якщо вибір один. */
function CreateQueue() {
  const subjects = useResource('subjects', loadSubjects);
  const [subject, setSubject] = useState<Schema['Subject']>();
  const [teacherID, setTeacherID] = useState<number>();
  const { busy, run } = useAction();
  const create = (type: Schema['QueueType']) => {
    if (!subject || !teacherID) return;
    void run(async () => {
      const queue = await read(api.POST('/api/queues', { body: { subjectId: subject.id, teacherId: teacherID, type } }));
      navigate(`queues/${queue.id}`);
    }, 'Чергу відкрито');
  };
  if (subject && teacherID) {
    return (
      <>
        <p className="mb-4 font-medium">{subject.name}. Де здаєте?</p>
        <div className="grid gap-2">
          <Button disabled={busy} onClick={() => create('lesson')}>
            На парі
          </Button>
          <Button tone="plain" disabled={busy} onClick={() => create('consultation')}>
            На консультації
          </Button>
        </div>
      </>
    );
  }
  if (subject) {
    return (
      <>
        <p className="mb-2 font-medium">{subject.name}. Хто приймає?</p>
        <Sheet>
          {subject.teachers.map((teacher) => (
            <Row key={teacher.id} title={teacher.name} note={teacher.subgroup > 0 && `${teacher.subgroup} підгрупа`} onClick={() => setTeacherID(teacher.id)} />
          ))}
        </Sheet>
      </>
    );
  }
  return (
    <Loaded resource={subjects}>
      {(list) => (
        <Sheet>
          {list.map((item) => (
            <Row
              key={item.id}
              title={item.name}
              onClick={() => {
                setSubject(item);
                setTeacherID(item.teachers.length === 1 ? item.teachers[0]?.id : undefined);
              }}
            />
          ))}
        </Sheet>
      )}
    </Loaded>
  );
}
