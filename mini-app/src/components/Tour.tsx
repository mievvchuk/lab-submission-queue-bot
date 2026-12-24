import { useEffect, useId, useRef, useState } from 'react';
import type { TourStep } from '../utils/tour';
import { Button, LinkButton } from './ui';

interface Spot {
  top: number;
  left: number;
  width: number;
  height: number;
  fixed: boolean;
}

const margin = 6;

/** Прокручує сторінку до ділянки й повертає її межі. Те, що сховала б панель із текстом, відрізаємо. */
function findSpot(target: string, panelHeight: number): Spot | null {
  const element = document.querySelector(`[data-tour="${target}"]`);
  if (!element) return null;
  const fixed = getComputedStyle(element).position === 'fixed';
  if (!fixed) {
    const { top, height } = element.getBoundingClientRect();
    const free = window.innerHeight - panelHeight - height - 3 * margin;
    const shift = top - Math.max(2 * margin, Math.min(72, free)); // Високу ділянку піднімаємо ближче до верху екрана.
    if (Math.abs(shift) > 1) window.scrollBy(0, shift);
  }
  const box = element.getBoundingClientRect();
  const left = Math.max(box.left - margin, 3);
  const right = Math.min(box.right + margin, document.documentElement.clientWidth - 3);
  const bottom = Math.min(box.bottom + margin, window.innerHeight - (fixed ? 3 : panelHeight + 2 * margin));
  const top = box.top - margin;
  return { top, left, width: right - left, height: Math.max(bottom - top, 0), fixed };
}

const same = (a: Spot | null, b: Spot | null) => JSON.stringify(a) === JSON.stringify(b);

/** Покрокова інструкція поверх справжніх сторінок. Модальний dialog не дає натиснути нічого під ним. */
export function Tour({ steps, index, onMove, onClose }: { steps: TourStep[]; index: number; onMove: (index: number) => void; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const panel = useRef<HTMLDivElement>(null);
  const [spot, setSpot] = useState<Spot | null>(null);
  const heading = useId();
  const step = steps[index];
  const target = step?.target;

  useEffect(() => {
    if (!dialog.current?.open) dialog.current?.showModal();
    panel.current?.focus();
    // Запас унизу дає змогу підняти над панеллю навіть останню ділянку сторінки.
    document.body.style.paddingBottom = '100dvh';
    return () => {
      document.body.style.paddingBottom = '';
      window.scrollTo(0, 0);
    };
  }, []);

  // Сторінка довантажує дані й змінює висоту, тому межі перевіряємо щокадру.
  useEffect(() => {
    let frame = 0;
    const follow = () => {
      const next = target ? findSpot(target, panel.current?.offsetHeight ?? 0) : null;
      setSpot((previous) => (same(previous, next) ? previous : next));
      frame = requestAnimationFrame(follow);
    };
    frame = requestAnimationFrame(follow);
    return () => cancelAnimationFrame(frame);
  }, [target]);

  if (!step) return null;
  const intro = index === 0;
  const final = index === steps.length - 1;
  return (
    <dialog ref={dialog} aria-labelledby={heading} onClose={onClose} className={`fixed inset-0 m-0 h-full max-h-none w-full max-w-none overflow-hidden text-content backdrop:bg-transparent ${spot ? 'bg-transparent' : 'bg-black/60'}`}>
      {spot && (
        <div
          data-spot={target}
          className="pointer-events-none fixed rounded-2xl border-3 border-call shadow-[0_0_0_200vmax_rgb(0_0_0/0.6)] transition-all duration-200"
          style={{ top: spot.top, left: spot.left, width: spot.width, height: spot.height }}
        />
      )}
      <div
        ref={panel}
        tabIndex={-1}
        className="fixed inset-x-0 mx-auto max-h-[60dvh] max-w-xl overflow-y-auto rounded-t-3xl bg-paper p-5 pb-[calc(1.25rem+env(safe-area-inset-bottom))] outline-none"
        style={{ bottom: spot?.fixed ? window.innerHeight - spot.top + margin : 0 }}
      >
        <div aria-live="polite">
          <h2 id={heading} className="text-xl font-bold">
            {step.title}
          </h2>
          <p className="mt-2">{step.text}</p>
        </div>
        {intro ? (
          <div className="mt-5 grid gap-2">
            <Button onClick={() => onMove(1)}>Показати</Button>
            <Button tone="plain" onClick={onClose}>
              Не зараз
            </Button>
            <p className="text-center text-sm text-muted">Інструкцію завжди можна відкрити у профілі.</p>
          </div>
        ) : (
          <>
            <div className="mt-5 grid grid-cols-2 gap-2">
              <Button tone="plain" onClick={() => onMove(index - 1)}>
                Назад
              </Button>
              <Button onClick={() => (final ? onClose() : onMove(index + 1))}>{final ? 'Готово' : 'Далі'}</Button>
            </div>
            <div className="mt-2 flex min-h-11 items-center justify-between gap-3">
              <span className="text-sm text-muted tabular-nums">
                {index} з {steps.length - 1}
              </span>
              {!final && <LinkButton onClick={onClose}>Завершити</LinkButton>}
            </div>
          </>
        )}
      </div>
    </dialog>
  );
}
