import { useState } from 'react';
import type { Schema } from '../api/client';
import { Button, Dialog } from './ui';

export interface Plan {
  labs: number[];
  minutes: number;
}

const steps = [10, 15, 20, 30, 45, 60, 90];

/** Вибір робіт і часу. Час не може перевищити суму лімітів обраних робіт — це правило перевіряє й сервер. */
export function PlanDialog({ queue, open, busy, onSave, onClose }: { queue: Schema['Queue']; open: boolean; busy: boolean; onSave: (plan: Plan) => void; onClose: () => void }) {
  return (
    <Dialog title="Роботи і час" open={open} onClose={onClose}>
      <PlanForm queue={queue} busy={busy} onSave={onSave} />
    </Dialog>
  );
}

function PlanForm({ queue, busy, onSave }: { queue: Schema['Queue']; busy: boolean; onSave: (plan: Plan) => void }) {
  const start = queue.mine ?? queue.suggested;
  const [labs, setLabs] = useState(start?.labs ?? []);
  const [minutes, setMinutes] = useState(start?.minutes ?? 0);
  const limitOf = (numbers: number[]) => queue.labs.filter((lab) => numbers.includes(lab.number)).reduce((sum, lab) => sum + lab.maxMinutes, 0);
  const limit = limitOf(labs);
  const toggle = (number: number) => {
    const next = labs.includes(number) ? labs.filter((lab) => lab !== number) : [...labs, number].sort((a, b) => a - b);
    setLabs(next);
    setMinutes(limitOf(next));
  };
  return (
    <>
      <fieldset>
        <legend className="mb-2 font-medium">Що здаватимете?</legend>
        <div className="grid grid-cols-4 gap-2">
          {queue.labs
            .filter((lab) => !lab.done)
            .map((lab) => (
              <label key={lab.number} title={lab.title} className="cursor-pointer">
                <input type="checkbox" className="peer sr-only" checked={labs.includes(lab.number)} onChange={() => toggle(lab.number)} />
                <span className="grid min-h-12 place-items-center rounded-xl bg-sheet font-semibold peer-checked:bg-ink peer-checked:text-on-ink peer-focus-visible:outline-3 peer-focus-visible:outline-offset-2 peer-focus-visible:outline-ink">
                  ЛР {lab.number}
                </span>
              </label>
            ))}
        </div>
      </fieldset>
      {limit > 0 && (
        <fieldset className="mt-5">
          <legend className="mb-2 font-medium">Скільки хвилин потрібно?</legend>
          <div className="flex flex-wrap gap-2">
            {[...steps.filter((step) => step < limit), limit].map((step) => (
              <label key={step} className="cursor-pointer">
                <input type="radio" name="minutes" className="peer sr-only" checked={minutes === step} onChange={() => setMinutes(step)} />
                <span className="grid min-h-12 min-w-14 place-items-center rounded-xl bg-sheet px-3 font-semibold tabular-nums peer-checked:bg-ink peer-checked:text-on-ink peer-focus-visible:outline-3 peer-focus-visible:outline-offset-2 peer-focus-visible:outline-ink">
                  {step}
                </span>
              </label>
            ))}
          </div>
        </fieldset>
      )}
      <Button className="mt-6 w-full" disabled={busy || labs.length === 0} onClick={() => onSave({ labs, minutes })}>
        {queue.mine ? 'Зберегти' : 'Записатися'}
      </Button>
    </>
  );
}
