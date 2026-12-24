import { api, read, type Schema } from '../api/client';
import { useAction } from '../hooks/useAction';
import { formatTime } from '../utils/format';
import { Button } from './ui';

type Turn = Schema['Turn'];
type Action = Schema['TurnResponse']['action'];

const answers: Partial<Record<Turn, { label: string; action: Action; minutes?: number }[]>> = {
  pending: [
    { label: 'Я на місці', action: 'present' },
    { label: 'Запізнююсь на 10 хв', action: 'late', minutes: 10 },
    { label: 'Сьогодні не буду', action: 'absent' },
  ],
  late: [
    { label: 'Я на місці', action: 'present' },
    { label: 'Сьогодні не буду', action: 'absent' },
  ],
  present: [{ label: 'Пропустити мою чергу', action: 'skip' }],
  called: [
    { label: 'Готовий здавати', action: 'ready' },
    { label: 'Не готовий, пропустити', action: 'skip' },
  ],
  serving: [{ label: 'Потрібно ще 10 хв', action: 'extend', minutes: 10 }],
  absent: [{ label: 'Уже готовий', action: 'present' }],
  not_ready: [{ label: 'Уже готовий', action: 'present' }],
  skipped: [{ label: 'Уже готовий', action: 'present' }],
};

const questions: Partial<Record<Turn, string>> = {
  pending: 'Почалася здача. Ви на місці?',
  late: 'Чекаємо на вас. Уже на місці?',
  present: 'Вас покличуть, коли підійде черга.',
  called: 'Ваша черга. Підходьте до викладача.',
  serving: 'Ви здаєте роботу.',
};

/** Відповідь студента під час здачі. Набір кнопок той самий, що й у боті. */
export function TurnActions({ queue, onChange }: { queue: Schema['Queue']; onChange: (queue: Schema['Queue']) => void }) {
  const { busy, run } = useAction();
  const lesson = queue.lesson;
  const options = lesson?.token ? answers[lesson.turn] : undefined;
  if (!lesson || !options) return null;
  const until = lesson.turn === 'serving' ? lesson.turnEnds : lesson.deadline;
  return (
    <div data-tour="turn">
      <p className="font-medium">
        {questions[lesson.turn] ?? 'Вас пропущено, але місце збережено.'}
        {until && ` До ${formatTime(until)}.`}
      </p>
      <div className="mt-3 grid gap-2">
        {options.map((option, index) => (
          <Button
            key={option.action}
            tone={index === 0 ? 'primary' : 'plain'}
            disabled={busy}
            onClick={() =>
              void run(async () => {
                const body = { token: lesson.token, action: option.action, minutes: option.minutes };
                onChange(await read(api.POST('/api/turns', { body })));
              }, 'Відповідь збережено')
            }
          >
            {option.label}
          </Button>
        ))}
      </div>
    </div>
  );
}
