import type { Schema } from '../api/client';
import { Button, Page } from '../components/ui';
import { useSession } from '../hooks/profile';
import { SubjectPage } from './JournalPage';
import { Details, Entries, JoinPanel, Mine } from './QueuePage';

const ignore = () => undefined;
const student = { revision: 0, mine: false, status: 'waiting', statusLabel: 'Очікує', minutes: 20, wish: '' } as const;

function exampleQueue(name: string, part: string): Schema['Queue'] {
  const called = part === 'called';
  const mine: Schema['QueueEntry'] = { ...student, id: 3, position: called ? 1 : 3, name, mine: true, labs: [2], ...(called && { status: 'called', statusLabel: 'Ваша черга' }) };
  const others: Schema['QueueEntry'][] = [
    { ...student, id: 1, position: 1, name: 'Студентка А', labs: [1] },
    { ...student, id: 2, position: 2, name: 'Студент Б', labs: [1, 2], wish: 'lower' },
  ];
  const joined = part !== 'join';
  return {
    id: 0, subjectId: 0, subject: 'Назва предмета', shortSubject: 'Приклад черги', teacher: 'Викладач', type: 'lesson', state: 'open', stateLabel: 'Запис відкрито',
    description: '', capacity: null, subgroup: 0, available: true, planned: null, freePlaces: [],
    count: joined ? 3 : 2,
    mine: joined ? mine : null,
    ahead: called ? 0 : 2,
    labs: [
      { number: 1, title: '', maxMinutes: 20, done: true },
      { number: 2, title: '', maxMinutes: 20, done: false },
    ],
    suggested: joined ? null : { labs: [2], minutes: 20 },
    lesson: called ? { endsAt: '', collecting: false, current: '', token: 'example', turn: 'called', turnLabel: '', deadline: null, turnEnds: null } : null,
    entries: called ? [mine] : joined ? [...others, mine] : others,
  };
}

const cell = (grade: number | null) => [{ part: 1, grade, optional: false, revision: null, note: '' }];
const exampleSubject: Schema['GradeSubject'] = {
  key: '', name: 'Приклад предмета', control: 'exam',
  works: [
    { number: 1, title: 'Лабораторна 1', attestation: 1, cells: cell(5) },
    { number: 2, title: 'Лабораторна 2', attestation: 1, cells: cell(4) },
    { number: 3, title: 'Лабораторна 3', attestation: 1, cells: cell(null) },
  ],
  attestations: [{ number: 1, average: 4.5, automatic: 5, actual: null, filled: 2, total: 3 }],
  results: [],
};

/** Вигадані дані для інструкції: справжньої черги чи оцінок у студента може ще не бути. */
export function ExamplePage({ part }: { part: string }) {
  const { profile } = useSession();
  if (part === 'journal') return <SubjectPage subject={exampleSubject} period="" journal={{ reload: () => Promise.resolve(), set: ignore }} />;
  const queue = exampleQueue(profile.name, part);
  return (
    <Page
      title={queue.shortSubject}
      action={
        profile.admin && (
          <span data-tour="manage-queue">
            <Button tone="plain">Керувати</Button>
          </span>
        )
      }
    >
      <Details queue={queue} />
      {queue.mine ? <Mine queue={queue} onChange={ignore} onOpen={ignore} /> : <JoinPanel queue={queue} onChange={ignore} onOpen={ignore} />}
      <Entries queue={queue} />
    </Page>
  );
}
