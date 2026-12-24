import { useState } from 'react';
import { api, ApiError, read, type Schema } from '../api/client';
import { Button, Confirm, Dialog, Empty, Field, FileButton, LinkButton, Row, Section, Sheet } from '../components/ui';
import { useAction } from '../hooks/useAction';
import type { Resource } from '../hooks/useResource';
import { formatDate, formatTime, plural } from '../utils/format';
import { newReplacement, ReplacementForm, replacementNote, type Editing } from './ReplacementForm';

const count = (list: unknown[]) => (list.length ? plural(list.length, 'заміна', 'заміни', 'замін') : 'Замін немає');

export function ImportList({ resource: { data }, onOpen }: { resource: Resource<Schema['ImportOverview']>; onOpen: (id: string) => void }) {
  // Без розпізнавання заміни вносять вручну нижче, тому розділ не потрібен.
  if (!data || (!data.enabled && !data.drafts.length)) return null;
  return (
    <Section title="Розпізнані заміни">
      {data.drafts.length > 0 && (
        <Sheet>
          {data.drafts.map((item) => (
            <Row
              key={item.id}
              title={formatDate(item.date)}
              note={`${item.source ? 'Канал' : 'Фото'}: ${count(item.replacements)}${item.problem ? ', потрібна перевірка' : ''}`}
              onClick={() => onOpen(item.id)}
            />
          ))}
        </Sheet>
      )}
      {data.enabled && (
        <PhotoUpload />
      )}
      {data.enabled && (
        <p className="mt-2 text-sm text-muted">
          Або надішліть фото боту. Чернетка з’явиться тут за кілька хвилин.
          {data.checked && ` Канал перевірено ${formatDate(data.checked)} о ${formatTime(data.checked)}.`}
        </p>
      )}
      {data.enabled && data.problem && <p className="mt-2 text-sm text-alert">Канал: {data.problem}</p>}
    </Section>
  );
}

function PhotoUpload() {
  const { busy, run } = useAction();
  const upload = async (photos: File[]) => {
    if (photos.length === 0) return;
    const album = crypto.randomUUID();
    const send = async () => {
      if (photos.length > 2) throw new ApiError('Оберіть не більше двох фото однієї таблиці.', 'invalid');
      for (const photo of photos) {
        // Тип схеми для файлу — рядок, а насправді openapi-fetch передає його без змін.
        const options = { params: { query: { album } }, body: photo as unknown as string, bodySerializer: (body: unknown) => body as BodyInit, headers: { 'Content-Type': 'application/octet-stream' } };
        await read(api.POST('/api/admin/imports/photos', options));
      }
    };
    await run(send, 'Фото надіслано. Читаємо таблицю…');
  };
  return <FileButton label="Завантажити фото таблиці" accept="image/jpeg,image/png,image/webp" multiple disabled={busy} onSelect={(files) => void upload(files)} />;
}

/** Чернетка розпізнаної таблиці. Група бачить заміни лише після публікації. */
export function ImportReview({ draft, reload, onClose }: { draft: Schema['Import']; reload: () => Promise<void>; onClose: () => void }) {
  const [date, setDate] = useState(draft.date);
  const [editing, setEditing] = useState<Editing>();
  const [confirming, setConfirming] = useState(false);
  const { busy, run } = useAction();
  const params = { path: { id: draft.id } };
  const { revision } = draft;

  // Після відмови теж оновлюємо: чернетку або день міг змінити інший координатор.
  const save = async (body: Schema['ImportSave'], done: string) => {
    if (await run(async () => void (await read(api.PUT('/api/admin/imports/{id}', { params, body }))), done)) setEditing(undefined);
    await reload();
  };
  const publish = async () => {
    const done = await run(async () => void (await read(api.POST('/api/admin/imports/{id}/publish', { params, body: { revision } }))), 'Заміни опубліковано');
    setConfirming(false);
    if (done) onClose();
    await reload();
  };
  const reject = async () => {
    if (await run(async () => void (await read(api.POST('/api/admin/imports/{id}/reject', { params, body: { revision } }))), 'Чернетку відхилено')) onClose();
    await reload();
  };
  return (
    <>
      <LinkButton onClick={onClose}>До всіх замін</LinkButton>
      {draft.problem && (
        <p role="alert" className="my-3 rounded-xl bg-alert-wash px-3 py-2 text-alert">
          {draft.problem}
        </p>
      )}
      <Field label="Дата таблиці" type="date" value={date} onChange={setDate} />
      {(date !== draft.date || draft.problem) && (
        <Button tone="plain" className="mb-4 w-full" disabled={busy || !date} onClick={() => void save({ revision, date, replacements: draft.replacements }, 'Дату збережено')}>
          Зберегти дату
        </Button>
      )}
      {draft.source && (
        <a className="font-medium underline" href={draft.source} target="_blank" rel="noreferrer">
          Відкрити допис у каналі
        </a>
      )}
      <Section title="Заміни" action={<LinkButton onClick={() => setEditing(newReplacement())}>Додати</LinkButton>}>
        {draft.replacements.length ? (
          <Sheet>
            {draft.replacements.map((item, index) => (
              <Row key={index} title={item.subject} note={replacementNote(item)} onClick={() => setEditing({ index, value: item })} />
            ))}
          </Sheet>
        ) : (
          <Empty>У таблиці немає замін для групи.</Empty>
        )}
        {draft.existing > 0 && <p className="mt-2 text-sm text-muted">Уже збережено на цей день: {count(Array(draft.existing).fill(0))}. Публікація повністю замінить їх.</p>}
      </Section>
      <Button className="mt-4 w-full" disabled={busy || !!draft.problem || date !== draft.date} onClick={() => setConfirming(true)}>
        Опублікувати
      </Button>
      <Button tone="danger" className="mt-2 w-full" disabled={busy} onClick={() => void reject()}>
        Відхилити
      </Button>
      <Confirm
        title="Опублікувати заміни?"
        text={`Розклад на ${formatDate(draft.date)} зміниться, а вся група отримає повідомлення.`}
        action="Опублікувати й повідомити"
        open={confirming}
        busy={busy}
        onConfirm={() => void publish()}
        onClose={() => setConfirming(false)}
      />
      <Dialog title={editing?.index === undefined ? 'Нова заміна' : 'Заміна'} open={editing !== undefined} onClose={() => setEditing(undefined)}>
        {editing && (
          <ReplacementForm editing={editing} list={draft.replacements} busy={busy} onSave={(replacements, done) => void save({ revision, date: draft.date, replacements }, done)} />
        )}
      </Dialog>
    </>
  );
}
