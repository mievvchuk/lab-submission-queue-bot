import { useCallback, useState } from 'react';
import { api, read, type Schema } from '../api/client';
import { loadRemaining } from '../api/requests';
import { PlanDialog, type Plan } from '../components/PlanDialog';
import { Ticket } from '../components/Ticket';
import { TurnActions } from '../components/TurnActions';
import { Button, Choice, Confirm, Dialog, Empty, Loaded, Page, Row, Section, Sheet } from '../components/ui';
import { useSession } from '../hooks/profile';
import { useAction } from '../hooks/useAction';
import { useLive } from '../hooks/useLive';
import { useResource } from '../hooks/useResource';
import { formatDate, formatLabs, formatRemaining, formatTime } from '../utils/format';
import { QueueControls } from './QueueControls';

type Queue = Schema['Queue'];
type Panel = 'plan' | 'passed' | 'swap' | 'leave' | 'finish' | 'controls' | 'place' | null;

export function QueuePage({ id }: { id: number }) {
  const { profile } = useSession();
  const load = useCallback(() => read(api.GET('/api/queues/{id}', { params: { path: { id } } })), [id]);
  const queue = useResource(`queue:${id}`, load);
  const [panel, setPanel] = useState<Panel>(null);
  const [chosen, setChosen] = useState<number>();
  useLive(queue.reload);
  return (
    <Page
      title={queue.data?.shortSubject ?? 'Черга'}
      back="queues"
      action={
        profile.admin &&
        queue.data && (
          <Button
            tone="plain"
            onClick={() => {
              setChosen(undefined);
              setPanel('controls');
            }}
          >
            Керувати
          </Button>
        )
      }
    >
      <Loaded resource={queue}>
        {(data) => (
          <>
            <Details queue={data} />
            {data.mine ? (
              <Mine queue={data} onChange={queue.set} onOpen={setPanel} />
            ) : (
              <JoinPanel queue={data} onChange={queue.set} onOpen={setPanel} />
            )}
            <Entries
              queue={data}
              onSelect={
                profile.admin
                  ? (entry) => {
                      setChosen(entry.id);
                      setPanel('controls');
                    }
                  : undefined
              }
            />
            <Panels queue={data} panel={panel} onChange={queue.set} onReload={queue.reload} onClose={() => setPanel(null)} />
            <Dialog title="Керування чергою" open={panel === 'controls'} onClose={() => setPanel(null)}>
              <QueueControls queue={data} chosen={chosen} onChange={queue.set} onReload={queue.reload} onClose={() => setPanel(null)} />
            </Dialog>
          </>
        )}
      </Loaded>
    </Page>
  );
}

export function Details({ queue }: { queue: Queue }) {
  const remaining = useResource('remaining', loadRemaining);
  const left = queue.type === 'lesson' ? remaining.data?.find((item) => item.subjectId === queue.subjectId) : undefined;
  return (
    <div className="mb-4 text-muted">
      {!queue.mine && (
        <p className="font-medium text-content">{queue.subject === queue.shortSubject ? queue.teacher : `${queue.subject}, ${queue.teacher}`}</p>
      )}
      <p>
        {queue.type === 'consultation' ? 'Консультація' : 'На парі'}. {queue.stateLabel}.
      </p>
      {left && left.count !== null && left.count > 0 && <p>Пар лишилося: {formatRemaining(left.count, left.lastDate)}</p>}
      {queue.planned && (
        <p className="font-semibold text-content">
          Початок {formatDate(queue.planned.startsAt)} о {formatTime(queue.planned.startsAt)}, {queue.planned.minutes} хв
        </p>
      )}
      {queue.description && <p className="mt-2 rounded-xl bg-sheet p-3 whitespace-pre-line text-content">{queue.description}</p>}
      {queue.lesson?.current && !queue.mine && (
        <p className="mt-2 font-semibold text-content">Зараз здає: {queue.lesson.current}</p>
      )}
    </div>
  );
}

export function JoinPanel({ queue, onChange, onOpen }: { queue: Queue; onChange: (queue: Queue) => void; onOpen: (panel: Panel) => void }) {
  const { busy, run } = useAction();
  if (queue.state !== 'open') return <Empty>Записатися зараз не можна: {queue.stateLabel.toLowerCase()}.</Empty>;
  if (!queue.available) return <Empty>Ця черга лише для {queue.subgroup} підгрупи.</Empty>;
  const suggested = queue.suggested;
  return (
    <div data-tour="join" className="grid gap-2">
      {suggested && (
        <Button disabled={busy} onClick={() => void run(async () => onChange(await join(queue, suggested)), 'Ви в черзі')}>
          Записатися{suggested.labs.length > 0 && `: ${formatLabs(suggested.labs)}, ${suggested.minutes} хв`}
        </Button>
      )}
      {queue.labs.some((lab) => !lab.done) && (
        <Button tone="plain" onClick={() => onOpen('plan')}>
          Обрати інші роботи
        </Button>
      )}
      {suggested && (
        <Button tone="plain" onClick={() => onOpen('place')}>
          Обрати місце
        </Button>
      )}
      {queue.labs.length > 0 && !suggested && <Empty>Усі роботи з цього предмета здано.</Empty>}
    </div>
  );
}

const join = (queue: Queue, plan: Plan & { position?: number }) => read(api.POST('/api/queues/{id}/entries', { params: { path: { id: queue.id } }, body: plan }));

export function Mine({ queue, onChange, onOpen }: { queue: Queue; onChange: (queue: Queue) => void; onOpen: (panel: Panel) => void }) {
  return (
    <Ticket queue={queue}>
      <TurnActions queue={queue} onChange={onChange} />
      <div data-tour="entry-actions" className={`grid grid-cols-2 gap-2 ${queue.lesson?.token ? 'mt-4 border-t border-line pt-4' : ''}`}>
        <Button className="col-span-2" tone={queue.lesson?.token && queue.lesson.turn !== 'serving' ? 'plain' : 'primary'} onClick={() => onOpen('passed')}>
          Роботу здано
        </Button>
        {queue.labs.length > 0 && (
          <Button tone="plain" onClick={() => onOpen('plan')}>
            Роботи і час
          </Button>
        )}
        <Button tone="plain" onClick={() => onOpen('swap')}>
          Обмін місцями
        </Button>
        <Button tone="plain" onClick={() => onOpen('finish')}>
          Перейти в кінець
        </Button>
        <Button tone="danger" onClick={() => onOpen('leave')}>
          Вийти
        </Button>
      </div>
    </Ticket>
  );
}

const wishes: Record<Schema['Wish'], string> = { '': '', higher: 'хоче вище', lower: 'хоче нижче' };

export function Entries({ queue, onSelect }: { queue: Queue; onSelect?: (entry: Schema['QueueEntry']) => void }) {
  const people = queue.entries.filter((entry) => entry.name);
  return (
    <div data-tour="entries">
      <Section title={people.length ? `У черзі ${people.length}` : 'У черзі'}>
        {people.length ? (
          <Sheet>
            {people.map((entry) => (
              <Row
                key={entry.id}
                title={
                  <span className="flex gap-3">
                    <span className="w-6 shrink-0 text-right font-bold text-muted tabular-nums">{entry.position}</span>
                    <span className={entry.mine ? 'font-bold' : ''}>{entry.mine ? `${entry.name} (ви)` : entry.name}</span>
                  </span>
                }
                note={<span className="block pl-9">{[formatLabs(entry.labs), wishes[entry.wish]].filter(Boolean).join(', ')}</span>}
                end={entry.status !== 'waiting' && <Status entry={entry} />}
                onClick={onSelect && (() => onSelect(entry))}
              />
            ))}
          </Sheet>
        ) : (
          <Empty>Поки нікого. Запишіться першими.</Empty>
        )}
      </Section>
    </div>
  );
}

function Status({ entry }: { entry: Schema['QueueEntry'] }) {
  const active = entry.status === 'called' || entry.status === 'in_progress';
  const label = entry.status === 'called' && !entry.mine ? 'Викликано' : entry.statusLabel;
  return <span className={`shrink-0 rounded-lg px-2 py-1 text-sm font-semibold ${active ? 'bg-call text-on-call' : 'bg-paper text-muted'}`}>{label}</span>;
}

interface PanelsProps {
  queue: Queue;
  panel: Panel;
  onChange: (queue: Queue) => void;
  onReload: () => Promise<void>;
  onClose: () => void;
}

function Panels({ queue, panel, onChange, onReload, onClose }: PanelsProps) {
  const { busy, run } = useAction();
  const mine = queue.mine;
  const suggested = queue.suggested ?? { labs: [], minutes: 0 };
  const reference = { queueId: queue.id, revision: mine?.revision ?? 0 };
  const params = { path: { id: mine?.id ?? 0 } };
  const change = async (act: () => Promise<Queue>, done: string) => {
    if (await run(async () => onChange(await act()), done)) onClose();
    else void onReload(); // Найчастіша причина відмови — чергу вже змінив хтось інший.
  };
  return (
    <>
      <PlanDialog
        queue={queue}
        open={panel === 'plan'}
        busy={busy}
        onClose={onClose}
        onSave={(plan) =>
          void change(
            () => (mine ? read(api.POST('/api/queue-entries/{id}/plan', { params, body: { ...reference, ...plan } })) : join(queue, plan)),
            mine ? 'Збережено' : 'Ви в черзі',
          )
        }
      />
      <Dialog title="Оберіть місце" open={panel === 'place' && mine === null} onClose={onClose}>
        <p className="mb-3">Вільні номери. Без вибору ви станете в кінець черги.</p>
        <div className="grid grid-cols-5 gap-2">
          {queue.freePlaces.map((position) => (
            <Button key={position} tone="plain" className="px-1 tabular-nums" disabled={busy} onClick={() => void change(() => join(queue, { labs: suggested.labs, minutes: suggested.minutes, position }), 'Ви в черзі')}>
              {position}
            </Button>
          ))}
        </div>
      </Dialog>
      <Dialog title="Що здано?" open={panel === 'passed' && mine !== null} onClose={onClose}>
        {mine && (
          <Passed
            labs={mine.labs}
            busy={busy}
            onSave={(labs) => void change(() => read(api.POST('/api/queue-entries/{id}/complete', { params, body: { ...reference, labs } })), 'Зараховано')}
          />
        )}
      </Dialog>
      <Dialog title="Обмін місцями" open={panel === 'swap' && mine !== null} onClose={onClose}>
        {mine && (
          <>
            <p className="mb-2">Позначка для всіх. Якщо бажання збігаються, бот повідомить обох.</p>
            <Choice
              label="Бажання"
              value={mine.wish}
              options={[
                { value: 'higher', label: 'Хочу вище' },
                { value: '', label: 'Не важливо' },
                { value: 'lower', label: 'Хочу нижче' },
              ]}
              onChange={(wish) =>
                void run(async () => onChange(await read(api.POST('/api/queue-entries/{id}/wish', { params, body: { ...reference, wish } }))), 'Збережено')
              }
            />
            <p className="mt-5 mb-2">Або запропонуйте обмін на ваше місце №{mine.position}:</p>
            <Sheet>
              {queue.entries
                .filter((entry) => entry.name && !entry.mine)
                .map((entry) => (
                  <Row
                    key={entry.id}
                    title={`${entry.position}. ${entry.name}`}
                    note={wishes[entry.wish]}
                    onClick={() =>
                      void run(async () => {
                        await read(api.POST('/api/queue-entries/{id}/swap', { params, body: { ...reference, targetId: entry.id, targetRevision: entry.revision } }));
                        onClose();
                      }, 'Пропозицію надіслано')
                    }
                  />
                ))}
            </Sheet>
          </>
        )}
      </Dialog>
      <Confirm
        title="Вийти з черги?"
        text="Ваше місце стане вільним. Повернути його не вийде, лише записатися знову."
        action="Вийти з черги"
        open={panel === 'leave' && mine !== null}
        busy={busy}
        onClose={onClose}
        onConfirm={() => void change(() => read(api.POST('/api/queue-entries/{id}/leave', { params, body: reference })), 'Ви вийшли з черги')}
      />
      <Confirm
        title="Перейти в кінець?"
        text="Ви станете останнім у черзі. Нездані роботи залишаться у вашому плані."
        action="Перейти в кінець"
        open={panel === 'finish' && mine !== null}
        busy={busy}
        onClose={onClose}
        onConfirm={() => void change(() => read(api.POST('/api/queue-entries/{id}/finish', { params, body: reference })), 'Ви в кінці черги')}
      />
    </>
  );
}

function Passed({ labs, busy, onSave }: { labs: number[]; busy: boolean; onSave: (labs: number[]) => void }) {
  const [passed, setPassed] = useState(labs);
  return (
    <>
      <p className="mb-3">{labs.length ? 'Залиште позначки біля робіт, які прийняв викладач.' : 'Вас буде знято з черги, а здачу збережено в історії.'}</p>
      <div className="grid gap-2">
        {labs.map((lab) => (
          <label key={lab} className="flex min-h-12 cursor-pointer items-center gap-3 rounded-xl bg-sheet px-4 font-medium">
            <input
              type="checkbox"
              className="size-5 accent-ink"
              checked={passed.includes(lab)}
              onChange={() => setPassed(passed.includes(lab) ? passed.filter((item) => item !== lab) : [...passed, lab])}
            />
            Лабораторна {lab}
          </label>
        ))}
      </div>
      <Button className="mt-5 w-full" disabled={busy || (labs.length > 0 && passed.length === 0)} onClick={() => onSave(passed)}>
        Зарахувати
      </Button>
    </>
  );
}
