import { useCallback } from 'react';
import { api, read, type Schema } from '../api/client';
import { loadPolls, loadProgress, loadQueues, loadSwaps, loadWeek } from '../api/requests';
import { Ticket } from '../components/Ticket';
import { TurnActions } from '../components/TurnActions';
import { Button, Empty, LinkButton, Loaded, Page, Section, Sheet } from '../components/ui';
import { useSession } from '../hooks/profile';
import { navigate } from '../hooks/router';
import { useAction } from '../hooks/useAction';
import { useLive } from '../hooks/useLive';
import { useResource } from '../hooks/useResource';
import { PollCard } from './PollsPage';
import { LessonRow } from './SchedulePage';

const thisWeek = () => loadWeek(0);

export function HomePage() {
  const { profile } = useSession();
  const queues = useResource('queues', loadQueues);
  const swaps = useResource('swaps', loadSwaps);
  const week = useResource('week:0', thisWeek);
  const progress = useResource('progress', loadProgress);
  const polls = useResource('polls', loadPolls);
  const { reload: reloadQueues } = queues;
  const { reload: reloadSwaps } = swaps;
  const refresh = useCallback(async () => {
    await Promise.all([reloadQueues(), reloadSwaps()]);
  }, [reloadQueues, reloadSwaps]);
  useLive(refresh);
  const today = week.data?.find((day) => day.today);
  const incoming = swaps.data?.filter((swap) => !swap.outgoing) ?? [];

  const active = polls.data?.filter((poll) => poll.active) ?? [];

  return (
    <Page title={`Вітаємо, ${profile.name.split(' ').at(-1)}`}>
      {incoming.map((swap) => (
        <SwapCard key={swap.token} swap={swap} onDone={refresh} />
      ))}
      <div data-tour="mine">
        <Loaded resource={queues}>
          {(list) => {
            const mine = list.filter((queue) => queue.mine);
            if (mine.length === 0) {
              return (
                <Empty action={<Button onClick={() => navigate('queues')}>Обрати чергу</Button>}>Ви ще не записані в жодну чергу.</Empty>
              );
            }
            return (
              <div className="space-y-3">
                {mine.map((queue) => (
                  <Ticket key={queue.id} queue={queue} onOpen={() => navigate(`queues/${queue.id}`)}>
                    {queue.lesson?.token && <TurnActions queue={queue} onChange={() => void refresh()} />}
                  </Ticket>
                ))}
              </div>
            );
          }}
        </Loaded>
      </div>

      {active.length > 0 && (
        <Section title="Опитування" action={<LinkButton onClick={() => navigate('polls')}>Усі</LinkButton>}>
          <div className="space-y-3">
            {active.map((poll) => (
              <PollCard key={poll.id} poll={poll} onChange={polls.reload} />
            ))}
          </div>
        </Section>
      )}

      <div data-tour="today">
        <Section title="Сьогодні" action={<LinkButton onClick={() => navigate('schedule')}>Весь тиждень</LinkButton>}>
          <Loaded resource={week}>
            {() =>
              today?.lessons.length ? (
                <Sheet>
                  {today.lessons.map((lesson, index) => (
                    <LessonRow key={index} lesson={lesson} />
                  ))}
                </Sheet>
              ) : (
                <Empty>Сьогодні пар немає.</Empty>
              )
            }
          </Loaded>
        </Section>
      </div>

      <div data-tour="labs">
        <Section title="Лабораторні">
          <Loaded resource={progress}>
            {(data) =>
              data.subjects.length ? (
                <div className="space-y-4 rounded-2xl bg-sheet p-4">
                  {data.subjects.map((subject) => (
                    <LabProgress key={subject.subjectId} subject={subject} />
                  ))}
                </div>
              ) : (
                <Empty>Перелік лабораторних ще не додано.</Empty>
              )
            }
          </Loaded>
        </Section>
      </div>
    </Page>
  );
}

function LabProgress({ subject }: { subject: Schema['SubjectProgress'] }) {
  return (
    <div>
      <div className="flex justify-between gap-3">
        <h3 className="font-medium">{subject.name}</h3>
        <span className="shrink-0 text-sm text-muted tabular-nums">
          {subject.done} з {subject.total}
        </span>
      </div>
      <ul className="mt-2 flex flex-wrap gap-1.5">
        {subject.labs.map((lab) => (
          <li
            key={lab.number}
            title={lab.title}
            className={`grid h-8 min-w-8 place-items-center rounded-lg px-1.5 text-sm font-semibold tabular-nums ${lab.done ? 'bg-done-wash text-done' : 'border border-line text-muted'}`}
          >
            <span aria-hidden="true">{lab.done ? `${lab.number} ✓` : lab.number}</span>
            <span className="sr-only">
              Лабораторна {lab.number}: {lab.done ? 'здано' : 'не здано'}
            </span>
          </li>
        ))}
      </ul>
    </div>
  );
}

function SwapCard({ swap, onDone }: { swap: Schema['Swap']; onDone: () => Promise<void> }) {
  const { busy, run } = useAction();
  const answer = (accept: boolean) =>
    void run(
      async () => {
        await read(api.POST('/api/swaps/{token}', { params: { path: { token: swap.token } }, body: { accept } }));
        await onDone();
      },
      accept ? 'Місцями обмінялися' : 'Обмін відхилено',
    );
  return (
    <article className="mb-3 rounded-2xl bg-sheet p-4">
      <p className="font-medium">
        {swap.name} пропонує обмін: ваше місце №{swap.myPosition} на №{swap.theirPosition}
      </p>
      <div className="mt-3 grid grid-cols-2 gap-2">
        <Button disabled={busy} onClick={() => answer(true)}>
          Обмінятися
        </Button>
        <Button tone="plain" disabled={busy} onClick={() => answer(false)}>
          Відхилити
        </Button>
      </div>
    </article>
  );
}
