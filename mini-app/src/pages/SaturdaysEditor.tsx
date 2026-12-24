import { useState } from 'react';
import { api, read, type Schema } from '../api/client';
import { loadSaturdays } from '../api/requests';
import { Button, Choice, Dialog, Loaded, Row, Sheet } from '../components/ui';
import { useAction } from '../hooks/useAction';
import { useResource } from '../hooks/useResource';
import { formatDate, plural } from '../utils/format';
import { days, pairs } from '../utils/timetable';
import { AnnounceButton } from './ScheduleEditPage';

type Saturday = Schema['Saturday'];

const weeks: { value: Saturday['week']; label: string }[] = [
  { value: '', label: 'За датою' },
  { value: 'numerator', label: 'Чисельник' },
  { value: 'denominator', label: 'Знаменник' },
];

function describe({ day, week, pairs: count }: Saturday) {
  if (!day) return 'Вихідний';
  const parts = [days.find((item) => item.value === day)?.label, week && weeks.find((item) => item.value === week)?.label.toLowerCase(), count > 0 && plural(count, 'пара', 'пари', 'пар')];
  return `Робоча: ${parts.filter(Boolean).join(', ').toLowerCase()}`;
}

export function SaturdaysEditor() {
  const saturdays = useResource('saturdays', loadSaturdays);
  const [chosen, setChosen] = useState<string>();
  return (
    <Loaded resource={saturdays}>
      {(list) => {
        const saturday = list.find((item) => item.date === chosen);
        return (
          <>
            <Sheet>
              {list.map((item) => (
                <Row key={item.date} title={formatDate(item.date)} note={<span className={item.day ? 'font-semibold text-ink' : ''}>{describe(item)}</span>} onClick={() => setChosen(item.date)} />
              ))}
            </Sheet>
            <Dialog title={saturday ? `Субота, ${formatDate(saturday.date)}` : ''} open={saturday !== undefined} onClose={() => setChosen(undefined)}>
              {saturday && <SaturdayForm key={saturday.date} saturday={saturday} onSaved={saturdays.reload} />}
            </Dialog>
          </>
        );
      }}
    </Loaded>
  );
}

function SaturdayForm({ saturday, onSaved }: { saturday: Saturday; onSaved: () => Promise<void> }) {
  const [draft, setDraft] = useState(saturday);
  const { busy, run } = useAction();
  const save = (next: Saturday, done: string) =>
    run(async () => {
      const { date, ...body } = next;
      await read(api.PUT('/api/admin/saturdays/{date}', { params: { path: { date } }, body }));
      setDraft(next);
      await onSaved();
    }, done);
  return (
    <>
      <p className="mb-2 font-medium">За розкладом якого дня</p>
      <Choice
        label="День"
        value={draft.day}
        onChange={(day) => setDraft({ ...draft, day })}
        options={days.filter((day) => day.value !== 'saturday').map(({ value, short }) => ({ value: value as Saturday['day'], label: short }))}
      />
      <p className="mt-4 mb-2 font-medium">Тиждень</p>
      <Choice label="Тиждень" value={draft.week} onChange={(week) => setDraft({ ...draft, week })} options={weeks} />
      <p className="mt-4 mb-2 font-medium">Скільки перших пар</p>
      <Choice
        label="Кількість пар"
        value={draft.pairs}
        onChange={(count) => setDraft({ ...draft, pairs: count })}
        options={[{ value: 0, label: 'Усі' }, ...pairs.map((pair) => ({ value: pair, label: String(pair) }))]}
      />
      <Button className="mt-6 w-full" disabled={busy || !draft.day} onClick={() => void save(draft, 'Суботу збережено')}>
        Зробити робочою
      </Button>
      {saturday.day && (
        <Button tone="danger" className="mt-2 w-full" disabled={busy} onClick={() => void save({ date: saturday.date, day: '', week: '', pairs: 0 }, 'Субота вихідна')}>
          Зробити вихідною
        </Button>
      )}
      <AnnounceButton date={saturday.date} />
    </>
  );
}
