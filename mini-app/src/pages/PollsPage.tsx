import { useState } from 'react';
import { api, read, type Schema } from '../api/client';
import { loadPolls } from '../api/requests';
import { Button, Choice, Confirm, Dialog, Empty, Field, Loaded, Page, Toggle } from '../components/ui';
import { useSession } from '../hooks/profile';
import { useAction } from '../hooks/useAction';
import { useResource } from '../hooks/useResource';
import { formatDate, formatTime, plural } from '../utils/format';

type Poll = Schema['Poll'];

export function PollsPage() {
  const { profile } = useSession();
  const polls = useResource('polls', loadPolls);
  const [creating, setCreating] = useState(false);
  return (
    <Page
      title="Опитування"
      back=""
      action={
        profile.admin && (
          <span data-tour="create-poll">
            <Button onClick={() => setCreating(true)}>Створити</Button>
          </span>
        )
      }
    >
      <Loaded resource={polls}>
        {(list) =>
          list.length ? (
            <div className="space-y-3">
              {list.map((poll) => (
                <PollCard key={poll.id} poll={poll} admin={profile.admin} onChange={polls.reload} />
              ))}
            </div>
          ) : (
            <Empty>Опитувань ще не було.</Empty>
          )
        }
      </Loaded>
      <Dialog title="Нове опитування" open={creating} onClose={() => setCreating(false)}>
        <PollForm
          onDone={() => {
            setCreating(false);
            void polls.reload();
          }}
        />
      </Dialog>
    </Page>
  );
}

export function PollCard({ poll, admin, onChange }: { poll: Poll; admin?: boolean; onChange: () => Promise<void> }) {
  const { busy, run } = useAction();
  const [closing, setClosing] = useState(false);
  const params = { path: { id: poll.id } };
  const vote = (option: number) =>
    void run(
      async () => {
        await read(api.POST('/api/polls/{id}/vote', { params, body: { option } }));
        await onChange();
      },
      poll.options[option]?.mine ? 'Голос скасовано' : 'Голос прийнято',
    );
  const close = async () => {
    const act = async () => {
      await read(api.POST('/api/admin/polls/{id}/close', { params }));
      await onChange();
    };
    if (await run(act, 'Опитування закрито')) setClosing(false);
  };
  const notes = [
    plural(poll.total, 'голос', 'голоси', 'голосів'),
    poll.anonymous && 'анонімне',
    poll.active && poll.multiple && 'можна обрати кілька',
    !poll.active && 'закрито',
    poll.active && poll.closesAt && `до ${formatDate(poll.closesAt)}, ${formatTime(poll.closesAt)}`,
  ].filter(Boolean);
  return (
    <article className="rounded-2xl bg-sheet p-4" aria-label={poll.question}>
      <h2 className="font-semibold">{poll.question}</h2>
      <ul className="mt-3 space-y-2">
        {poll.options.map((option, index) => (
          <li key={option.text}>
            <button
              type="button"
              aria-pressed={option.mine}
              disabled={busy || !poll.active}
              onClick={() => vote(index)}
              className={`relative min-h-11 w-full overflow-hidden rounded-xl border px-3 py-2 text-left ${option.mine ? 'border-ink' : 'border-line'}`}
            >
              {poll.results && <span aria-hidden="true" className="absolute inset-y-0 left-0 bg-wash" style={{ width: `${share(option.votes, poll.total)}%` }} />}
              <span className="relative flex justify-between gap-3">
                <span className={option.mine ? 'font-semibold' : ''}>{option.mine ? `✓ ${option.text}` : option.text}</span>
                {poll.results && <span className="shrink-0 tabular-nums">{share(option.votes, poll.total)}%</span>}
              </span>
            </button>
            {option.voters.length > 0 && <p className="mt-1 px-3 text-sm text-muted">{option.voters.join(', ')}</p>}
          </li>
        ))}
      </ul>
      <p className="mt-3 text-sm text-muted">{notes.join(', ')}</p>
      {admin && poll.active && (
        <Button tone="danger" className="mt-3 w-full" onClick={() => setClosing(true)}>
          Закрити опитування
        </Button>
      )}
      <Confirm title="Закрити опитування?" text="Голосувати більше не можна буде, а студенти отримають підсумок." action="Закрити" open={closing} busy={busy} onClose={() => setClosing(false)} onConfirm={() => void close()} />
    </article>
  );
}

const share = (votes: number, total: number) => (total ? Math.round((votes * 100) / total) : 0);

function PollForm({ onDone }: { onDone: () => void }) {
  const [draft, setDraft] = useState<Schema['PollDraft']>({ question: '', options: [], anonymous: true, multiple: false, group: false, minutes: 0 });
  const [options, setOptions] = useState('');
  const { busy, run } = useAction();
  const change = (part: Partial<Schema['PollDraft']>) => setDraft({ ...draft, ...part });
  const lines = options.split('\n').filter((line) => line.trim());
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        void run(async () => void (await read(api.POST('/api/admin/polls', { body: { ...draft, options: lines } }))), 'Опитування надіслано').then((done) => done && onDone());
      }}
    >
      <Field label="Питання" value={draft.question} onChange={(question) => change({ question })} />
      <Field label="Варіанти" value={options} onChange={setOptions} multiline hint="Кожен варіант з нового рядка, від 2 до 10." />
      <Choice
        label="Кому"
        value={draft.group ? 1 : 0}
        options={[
          { value: 0, label: 'Кожному в бот' },
          { value: 1, label: 'У чат групи' },
        ]}
        onChange={(value) => change({ group: value === 1 })}
      />
      <div className="mt-4">
        <Choice
          label="Термін"
          value={draft.minutes}
          options={[
            { value: 0, label: 'Без терміну' },
            { value: 60, label: 'Година' },
            { value: 1440, label: 'Доба' },
            { value: 10080, label: 'Тиждень' },
          ]}
          onChange={(minutes) => change({ minutes })}
        />
      </div>
      <ul className="my-3">
        <Toggle label="Анонімне" note="Ніхто не бачить, хто як голосував" checked={draft.anonymous} onChange={(anonymous) => change({ anonymous })} />
        <Toggle label="Кілька варіантів" checked={draft.multiple} onChange={(multiple) => change({ multiple })} />
      </ul>
      <Button type="submit" className="w-full" disabled={busy || !draft.question.trim() || lines.length < 2}>
        Надіслати
      </Button>
    </form>
  );
}
