import type { ReactNode } from 'react';
import type { Schema } from '../api/client';
import { formatLabs, plural } from '../utils/format';

/** Талон студента: номер місця видно з першого погляду, жовтий корінець означає «вас викликано». */
export function Ticket({ queue, onOpen, children }: { queue: Schema['Queue']; onOpen?: () => void; children?: ReactNode }) {
  const mine = queue.mine;
  if (!mine) return null;
  const active = mine.status === 'called' || mine.status === 'in_progress';
  const details = (
    <>
      <span className="block text-lg leading-snug font-bold">{queue.subject}</span>
      <span className="mt-0.5 block text-sm text-muted">{queue.teacher}</span>
      <span className="mt-2 block text-sm">
        {formatLabs(mine.labs)}
        {mine.minutes > 0 && `, ${mine.minutes} хв`}
      </span>
      <span className={`mt-2 inline-block rounded-lg px-2 py-0.5 text-sm font-semibold ${active ? 'bg-call text-on-call' : 'bg-wash text-ink'}`}>
        {active ? mine.statusLabel : queue.ahead === 0 ? 'Ви наступні' : `Перед вами ${plural(queue.ahead, 'студент', 'студенти', 'студентів')}`}
      </span>
    </>
  );
  return (
    <article data-tour="ticket" className="overflow-hidden rounded-2xl bg-sheet">
      <div className="flex">
        <div data-active={active} className="ticket-stub grid w-28 shrink-0 content-center justify-items-center border-r-2 border-dashed border-line py-5">
          <span className="text-sm font-medium">Місце</span>
          <span className="text-6xl leading-none font-extrabold tracking-tight tabular-nums">{mine.position}</span>
        </div>
        {onOpen ? (
          <button type="button" onClick={onOpen} className="min-w-0 flex-1 p-4 text-left">
            {details}
          </button>
        ) : (
          <div className="min-w-0 flex-1 p-4">{details}</div>
        )}
      </div>
      {children && <div className="border-t border-line p-4">{children}</div>}
    </article>
  );
}
