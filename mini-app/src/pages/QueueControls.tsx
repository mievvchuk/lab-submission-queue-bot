import { useState } from 'react';
import { api, read, type Schema } from '../api/client';
import { loadPeople } from '../api/requests';
import { Button, Field, Loaded, Row, Section, Sheet } from '../components/ui';
import { navigate } from '../hooks/router';
import { useAction } from '../hooks/useAction';
import { useResource } from '../hooks/useResource';
import { formatDate, formatTime } from '../utils/format';

type Queue = Schema['Queue'];
type Command = Schema['EntryCommand']['command'];

interface ControlsProps {
  queue: Queue;
  chosen?: number;
  onChange: (queue: Queue) => void;
  onReload: () => Promise<void>;
  onClose: () => void;
}

/** Пульт координатора: вся черга або один студент, якщо його обрано у списку. */
export function QueueControls({ queue, chosen, onChange, onReload, onClose }: ControlsProps) {
  const entry = queue.entries.find((item) => item.id === chosen && item.name);
  return entry ? <EntryControls queue={queue} entry={entry} onChange={onChange} onReload={onReload} onClose={onClose} /> : <WholeQueue queue={queue} onChange={onChange} onReload={onReload} onClose={onClose} />;
}

function WholeQueue({ queue, onChange, onReload, onClose }: ControlsProps) {
  const { busy, run } = useAction();
  const [mode, setMode] = useState<'main' | 'add' | 'settings' | 'schedule' | 'archive' | 'restart'>('main');
  const params = { path: { id: queue.id } };
  const change = (act: () => Promise<Queue>, done: string) => run(async () => onChange(await act()), done);
  const setState = (action: Schema['StateChange']['action'], done: string) =>
    run(async () => {
      await read(api.POST('/api/queues/{id}/state', { params, body: { action } }));
      if (action === 'archive') navigate('queues');
      else await onReload();
    }, done);

  if (mode === 'add') return <AddStudent queue={queue} onChange={onChange} onClose={onClose} />;
  if (mode === 'schedule') return <Schedule queue={queue} onChange={onChange} onClose={onClose} />;
  if (mode === 'settings') return <Settings queue={queue} onChange={onChange} onClose={onClose} />;
  if (mode === 'archive' || mode === 'restart') {
    return (
      <>
        <p className="mb-4">
          {mode === 'archive'
            ? 'Черга зникне зі списку, а записи студентів буде закрито.'
            : 'Цю чергу буде архівовано, а студентів, які ще не здали, перенесено в нову.'}
        </p>
        <div className="grid gap-2">
          <Button
            tone="danger"
            disabled={busy}
            onClick={() =>
              mode === 'archive'
                ? void setState('archive', 'Чергу архівовано')
                : void run(async () => {
                    const created = await read(api.POST('/api/queues/{id}/restart', { params }));
                    navigate(`queues/${created.id}`);
                  }, 'Нову чергу відкрито')
            }
          >
            {mode === 'archive' ? 'Архівувати' : 'Почати заново'}
          </Button>
          <Button tone="plain" onClick={() => setMode('main')}>
            Не зараз
          </Button>
        </div>
      </>
    );
  }
  return (
    <div className="grid grid-cols-2 gap-2">
      <p className="col-span-2">{queue.lesson?.current ? `Зараз: ${queue.lesson.current}` : queue.lesson ? 'Нікого не викликано.' : 'Здачу ще не розпочато.'}</p>
      <Button className="col-span-2" disabled={busy} onClick={() => void change(() => read(api.POST('/api/queues/{id}/next', { params })), 'Студента викликано')}>
        Викликати наступного
      </Button>
      {queue.lesson ? (
        <Button className="col-span-2" tone="plain" disabled={busy} onClick={() => void change(() => read(api.DELETE('/api/queues/{id}/lesson', { params })), 'Здачу завершено')}>
          Завершити здачу
        </Button>
      ) : (
        <Button className="col-span-2" tone="plain" disabled={busy} onClick={() => void change(() => read(api.POST('/api/queues/{id}/lesson', { params, body: { minutes: 90 } })), 'Здачу розпочато')}>
          Почати здачу на 90 хв
        </Button>
      )}
      {!queue.lesson && queue.type === 'consultation' && (
        <Button className="col-span-2" tone="plain" onClick={() => setMode('schedule')}>
          {queue.planned ? `Початок ${formatDate(queue.planned.startsAt)} о ${formatTime(queue.planned.startsAt)}` : 'Призначити час початку'}
        </Button>
      )}
      {queue.state === 'open' ? (
        <>
          <Button tone="plain" disabled={busy} onClick={() => void setState('pause', 'Чергу призупинено')}>
            Призупинити
          </Button>
          <Button tone="plain" disabled={busy} onClick={() => void setState('close', 'Запис закрито')}>
            Закрити запис
          </Button>
        </>
      ) : (
        <Button className="col-span-2" tone="plain" disabled={busy} onClick={() => void setState('resume', 'Запис відкрито')}>
          Відновити чергу
        </Button>
      )}
      <Button tone="plain" onClick={() => setMode('add')}>
        Додати студента
      </Button>
      <Button tone="plain" onClick={() => setMode('settings')}>
        Опис і ліміт
      </Button>
      <Button tone="plain" onClick={() => setMode('restart')}>
        Почати заново
      </Button>
      <Button tone="danger" onClick={() => setMode('archive')}>
        Архівувати
      </Button>
    </div>
  );
}

const commands: { command: Command; label: string }[] = [
  { command: 'call', label: 'Викликати' },
  { command: 'skip', label: 'Пропустити' },
  { command: 'return', label: 'Повернути' },
  { command: 'end', label: 'У кінець' },
  { command: 'complete', label: 'Зарахувати все' },
];

function EntryControls({ queue, entry, onChange, onReload, onClose }: ControlsProps & { entry: Schema['QueueEntry'] }) {
  const { busy, run } = useAction();
  const [position, setPosition] = useState(String(entry.position));
  const execute = async (command: Command, target?: number) => {
    const body = { queueId: queue.id, revision: entry.revision, command, position: target };
    const saved = await run(async () => onChange(await read(api.POST('/api/queue-entries/{id}/command', { params: { path: { id: entry.id } }, body }))), 'Збережено');
    if (saved) onClose();
    else await onReload();
  };
  return (
    <>
      <p className="mb-4 text-lg font-semibold">
        {entry.position}. {entry.name}
      </p>
      <div className="grid grid-cols-2 gap-2">
        {commands.map((item) => (
          <Button key={item.command} tone={item.command === 'call' ? 'primary' : 'plain'} disabled={busy} onClick={() => void execute(item.command)}>
            {item.label}
          </Button>
        ))}
        <Button tone="danger" disabled={busy} onClick={() => void execute('remove')}>
          Вилучити
        </Button>
      </div>
      <form
        className="mt-5"
        onSubmit={(event) => {
          event.preventDefault();
          void execute('move', Number(position));
        }}
      >
        <Field label="Номер місця" value={position} onChange={setPosition} inputMode="numeric" />
        <Button type="submit" tone="plain" className="w-full" disabled={busy || !/^[1-9]\d?$|^100$/.test(position)}>
          Перемістити
        </Button>
      </form>
    </>
  );
}

function AddStudent({ queue, onChange, onClose }: Pick<ControlsProps, 'queue' | 'onChange' | 'onClose'>) {
  const people = useResource('people', loadPeople);
  const { busy, run } = useAction();
  const joined = new Set(queue.entries.map((entry) => entry.name));
  const add = async (person: Schema['Person']) => {
    const act = async () => onChange(await read(api.POST('/api/queues/{id}/students', { params: { path: { id: queue.id } }, body: { studentId: person.id } })));
    if (await run(act, 'Студента додано')) onClose();
  };
  return (
    <Loaded resource={people}>
      {(list) => (
        <Sheet>
          {list
            .filter((person) => !person.blocked && !joined.has(person.name))
            .map((person) => (
              <Row key={person.id} title={person.name} onClick={busy ? undefined : () => void add(person)} />
            ))}
        </Sheet>
      )}
    </Loaded>
  );
}

/** Консультації немає в розкладі, тому здача починається в час, який призначив координатор. */
function Schedule({ queue, onChange, onClose }: Pick<ControlsProps, 'queue' | 'onChange' | 'onClose'>) {
  const [start, setStart] = useState('');
  const [minutes, setMinutes] = useState(String(queue.planned?.minutes ?? 90));
  const { busy, run } = useAction();
  const params = { path: { id: queue.id } };
  const finish = async (act: () => Promise<Queue>, done: string) => {
    if (await run(async () => onChange(await act()), done)) onClose();
  };
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        const body = { minutes: Number(minutes), startsAt: new Date(start).toISOString() };
        void finish(() => read(api.POST('/api/queues/{id}/lesson', { params, body })), 'Час призначено');
      }}
    >
      <Field label="Початок консультації" type="datetime-local" value={start} onChange={setStart} hint="У цей час бот сам запитає студентів, чи вони на місці." />
      <Field label="Тривалість, хвилин" value={minutes} onChange={setMinutes} inputMode="numeric" hint="Від 10 до 240." />
      <Button type="submit" className="w-full" disabled={busy || !start || !/^\d{2,3}$/.test(minutes)}>
        Призначити
      </Button>
      {queue.planned && (
        <Button tone="danger" className="mt-2 w-full" disabled={busy} onClick={() => void finish(() => read(api.DELETE('/api/queues/{id}/lesson', { params })), 'Призначений час скасовано')}>
          Скасувати призначений час
        </Button>
      )}
    </form>
  );
}

function Settings({ queue, onChange, onClose }: Pick<ControlsProps, 'queue' | 'onChange' | 'onClose'>) {
  const [description, setDescription] = useState(queue.description);
  const [capacity, setCapacity] = useState(queue.capacity === null ? '' : String(queue.capacity));
  const { busy, run } = useAction();
  const save = async () => {
    const body = { description, capacity: capacity === '' ? null : Number(capacity) };
    const act = async () => onChange(await read(api.PATCH('/api/queues/{id}', { params: { path: { id: queue.id } }, body })));
    if (await run(act, 'Збережено')) onClose();
  };
  return (
    <Section title="Опис і ліміт">
      <form
        onSubmit={(event) => {
          event.preventDefault();
          void save();
        }}
      >
        <Field label="Опис" value={description} onChange={setDescription} multiline hint="Наприклад, аудиторія або що взяти із собою." />
        <Field label="Найбільше студентів" value={capacity} onChange={setCapacity} inputMode="numeric" hint="Порожнє поле — без обмеження." />
        <Button type="submit" className="w-full" disabled={busy || !/^\d{0,3}$/.test(capacity)}>
          Зберегти
        </Button>
      </form>
    </Section>
  );
}
