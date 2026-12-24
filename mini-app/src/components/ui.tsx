import { AnimatePresence } from 'motion/react';
import * as m from 'motion/react-m';
import { useEffect, useId, useRef, type ReactNode } from 'react';
import { navigate } from '../hooks/router';
import type { Resource } from '../hooks/useResource';
import { showBackButton } from '../utils/telegram';
import { useToast } from './toast';

type Tone = 'primary' | 'plain' | 'danger' | 'call';

const tones: Record<Tone, string> = {
  primary: 'bg-ink text-on-ink',
  plain: 'bg-wash text-ink',
  danger: 'bg-alert-wash text-alert',
  call: 'bg-on-call text-call',
};

interface ButtonProps {
  children: ReactNode;
  onClick?: () => void;
  tone?: Tone;
  disabled?: boolean;
  type?: 'button' | 'submit';
  className?: string;
}

export function Button({ children, onClick, tone = 'primary', disabled, type = 'button', className = '' }: ButtonProps) {
  return (
    <button
      type={type}
      onClick={onClick}
      disabled={disabled}
      className={`min-h-12 rounded-xl px-4 py-2.5 font-semibold transition active:scale-[0.98] disabled:opacity-50 ${tones[tone]} ${className}`}
    >
      {children}
    </button>
  );
}

export function LinkButton({ children, onClick }: { children: ReactNode; onClick: () => void }) {
  return (
    <button type="button" onClick={onClick} className="-mx-2 min-h-11 px-2 font-semibold text-ink">
      {children}
    </button>
  );
}

/** Сторінка нижчого рівня показує кнопку «Назад» — системну в Telegram і власну в заголовку. */
export function Page({ title, back, action, children }: { title: string; back?: string; action?: ReactNode; children: ReactNode }) {
  useEffect(() => (back === undefined ? undefined : showBackButton(() => navigate(back))), [back]);
  return (
    <main className="mx-auto max-w-xl px-4 pt-4 pb-32">
      <header className="mb-4 flex min-h-11 items-center gap-2">
        {back !== undefined && (
          <button type="button" aria-label="Назад" onClick={() => navigate(back)} className="-ml-2 grid size-11 place-items-center text-ink">
            <svg viewBox="0 0 24 24" className="size-6 fill-none stroke-current stroke-2" aria-hidden="true">
              <path d="m15 5-7 7 7 7" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
          </button>
        )}
        <h1 className="flex-1 text-2xl leading-tight font-bold">{title}</h1>
        {action}
      </header>
      {children}
    </main>
  );
}

export function Section({ title, action, children }: { title: string; action?: ReactNode; children: ReactNode }) {
  return (
    <section className="mt-7">
      <div className="mb-2 flex min-h-8 items-center justify-between gap-3">
        <h2 className="text-lg font-bold">{title}</h2>
        {action}
      </div>
      {children}
    </section>
  );
}

/** Список рядків на одному аркуші. */
export function Sheet({ children }: { children: ReactNode }) {
  return <ul className="divide-y divide-line rounded-2xl bg-sheet px-4">{children}</ul>;
}

export function Row({ title, note, end, onClick }: { title: ReactNode; note?: ReactNode; end?: ReactNode; onClick?: () => void }) {
  const content = (
    <>
      <span className="min-w-0 flex-1">
        <span className="block font-medium">{title}</span>
        {note && <span className="block text-sm text-muted">{note}</span>}
      </span>
      {end}
    </>
  );
  return (
    <li>
      {onClick ? (
        <button type="button" onClick={onClick} className="flex min-h-14 w-full items-center gap-3 py-2.5 text-left">
          {content}
        </button>
      ) : (
        <div className="flex min-h-14 items-center gap-3 py-2.5">{content}</div>
      )}
    </li>
  );
}

export function Toggle({ label, note, checked, disabled, onChange }: { label: string; note?: string; checked: boolean; disabled?: boolean; onChange: (value: boolean) => void }) {
  return (
    <li>
      <label className="flex min-h-14 cursor-pointer items-center gap-3 py-2.5">
        <span className="flex-1">
          <span className="block font-medium">{label}</span>
          {note && <span className="block text-sm text-muted">{note}</span>}
        </span>
        <input type="checkbox" role="switch" className="peer sr-only" checked={checked} disabled={disabled} onChange={(event) => onChange(event.target.checked)} />
        <span className="h-7 w-12 rounded-full bg-line p-0.5 transition peer-checked:bg-ink peer-focus-visible:outline-3 peer-focus-visible:outline-offset-2 peer-focus-visible:outline-ink peer-checked:[&>span]:translate-x-5">
          <span className="block size-6 rounded-full bg-sheet transition" />
        </span>
      </label>
    </li>
  );
}

export function Choice<T extends string | number>({ label, options, value, onChange }: { label: string; options: { value: T; label: string }[]; value: T; onChange: (value: T) => void }) {
  const name = useId();
  return (
    <fieldset className="flex rounded-xl bg-wash p-1">
      <legend className="sr-only">{label}</legend>
      {options.map((option) => (
        <label key={option.value} className="flex-1 cursor-pointer">
          <input type="radio" name={name} className="peer sr-only" checked={option.value === value} onChange={() => onChange(option.value)} />
          <span className="grid min-h-10 place-items-center rounded-lg px-2 text-center text-sm font-semibold text-muted peer-checked:bg-sheet peer-checked:text-content peer-focus-visible:outline-3 peer-focus-visible:outline-ink">
            {option.label}
          </span>
        </label>
      ))}
    </fieldset>
  );
}

export function Field({ label, value, onChange, hint, multiline, inputMode, type = 'text', list }: { label: string; value: string; onChange: (value: string) => void; hint?: string; multiline?: boolean; inputMode?: 'numeric'; type?: 'text' | 'date' | 'time' | 'datetime-local'; list?: string }) {
  const id = useId();
  const style = 'mt-1 w-full rounded-xl border border-muted bg-sheet px-3 py-2.5 text-base';
  return (
    <div className="mb-4">
      <label htmlFor={id} className="font-medium">
        {label}
      </label>
      {multiline ? (
        <textarea id={id} rows={5} value={value} onChange={(event) => onChange(event.target.value)} className={style} />
      ) : (
        <input id={id} type={type} list={list} value={value} inputMode={inputMode} onChange={(event) => onChange(event.target.value)} className={style} />
      )}
      {hint && <p className="mt-1 text-sm text-muted">{hint}</p>}
    </div>
  );
}

/** Стан ресурсу: перше завантаження, помилка з повтором або готові дані. */
export function Loaded<T>({ resource, children }: { resource: Resource<T>; children: (data: T) => ReactNode }) {
  if (resource.data !== undefined) {
    return (
      <>
        {resource.error && (
          <p role="status" className="mb-3 rounded-xl bg-alert-wash px-3 py-2 text-sm text-alert">
            Не вдалося оновити. Показано останні дані.
          </p>
        )}
        {children(resource.data)}
      </>
    );
  }
  if (resource.error) return <Problem message={resource.error.message} onRetry={() => void resource.reload()} />;
  return (
    <div role="status" aria-label="Завантаження" className="space-y-3">
      <div className="h-28 animate-pulse rounded-2xl bg-sheet" />
      <div className="h-16 animate-pulse rounded-2xl bg-sheet" />
      <div className="h-16 animate-pulse rounded-2xl bg-sheet" />
    </div>
  );
}

export function Problem({ message, onRetry }: { message: string; onRetry?: () => void }) {
  return (
    <div role="alert" className="rounded-2xl bg-sheet p-5">
      <p>{message}</p>
      {onRetry && (
        <Button tone="plain" className="mt-4" onClick={onRetry}>
          Спробувати ще раз
        </Button>
      )}
    </div>
  );
}

export function Empty({ children, action }: { children: ReactNode; action?: ReactNode }) {
  return (
    <div className="rounded-2xl border border-dashed border-muted/50 p-5 text-muted">
      <p>{children}</p>
      {action && <div className="mt-4">{action}</div>}
    </div>
  );
}

/** Нижня панель. Елемент dialog сам утримує фокус і закривається клавішею Escape. */
export function Dialog({ title, open, onClose, children }: { title: string; open: boolean; onClose: () => void; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null);
  const heading = useId();
  useEffect(() => {
    const dialog = ref.current;
    if (open && !dialog?.open) dialog?.showModal();
    if (!open && dialog?.open) dialog.close();
  }, [open]);
  return (
    <dialog
      ref={ref}
      aria-labelledby={heading}
      onClose={onClose}
      onClick={(event) => {
        if (event.target === ref.current) onClose();
      }}
      className="mx-auto mt-auto mb-0 w-full max-w-xl rounded-t-3xl bg-paper text-content backdrop:bg-black/50"
    >
      {open && (
        <m.div initial={{ y: 40 }} animate={{ y: 0 }} transition={{ duration: 0.18 }} className="max-h-[85dvh] overflow-y-auto p-5 pb-[calc(1.25rem+env(safe-area-inset-bottom))]">
          <div className="mb-4 flex items-start justify-between gap-3">
            <h2 id={heading} className="text-xl font-bold">
              {title}
            </h2>
            <button type="button" aria-label="Закрити" onClick={onClose} className="-mt-2 -mr-2 grid size-11 shrink-0 place-items-center text-muted">
              <svg viewBox="0 0 24 24" className="size-5 stroke-current stroke-2" aria-hidden="true">
                <path d="m5 5 14 14M19 5 5 19" strokeLinecap="round" />
              </svg>
            </button>
          </div>
          {children}
        </m.div>
      )}
    </dialog>
  );
}

export function Confirm({ title, text, action, open, busy, onConfirm, onClose }: { title: string; text: string; action: string; open: boolean; busy: boolean; onConfirm: () => void; onClose: () => void }) {
  return (
    <Dialog title={title} open={open} onClose={onClose}>
      <p className="mb-5">{text}</p>
      <div className="grid gap-2">
        <Button tone="danger" disabled={busy} onClick={onConfirm}>
          {action}
        </Button>
        <Button tone="plain" onClick={onClose}>
          Не зараз
        </Button>
      </div>
    </Dialog>
  );
}

export function Toast() {
  const toast = useToast();
  // popover піднімає повідомлення над відкритою панеллю dialog.
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (toast) {
      ref.current?.hidePopover?.();
      ref.current?.showPopover?.();
    } else ref.current?.hidePopover?.();
  }, [toast]);
  return (
    <div ref={ref} popover="manual" role="status" aria-live="polite" className="fixed inset-x-0 top-[calc(0.75rem+env(safe-area-inset-top))] mx-auto w-full max-w-xl bg-transparent px-4">
      <AnimatePresence>
        {toast && (
          <m.p
            key={toast.id}
            initial={{ opacity: 0, y: -12 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0 }}
            className={`rounded-xl px-4 py-3 font-medium shadow-lg ${toast.kind === 'error' ? 'bg-alert-wash text-alert' : 'bg-content text-paper'}`}
          >
            {toast.text}
          </m.p>
        )}
      </AnimatePresence>
    </div>
  );
}

/** Кнопка вибору файлу. Поле очищується, щоб той самий файл можна було обрати ще раз. */
export function FileButton({ label, accept, multiple, disabled, onSelect }: { label: string; accept: string; multiple?: boolean; disabled?: boolean; onSelect: (files: File[]) => void }) {
  return (
    <label className={`mt-3 grid min-h-12 w-full cursor-pointer place-items-center rounded-xl bg-wash px-4 font-semibold text-ink focus-within:outline-2 ${disabled ? 'opacity-50' : ''}`}>
      {label}
      <input
        type="file"
        accept={accept}
        multiple={multiple}
        disabled={disabled}
        className="sr-only"
        onChange={(event) => {
          onSelect([...(event.target.files ?? [])]);
          event.target.value = '';
        }}
      />
    </label>
  );
}
