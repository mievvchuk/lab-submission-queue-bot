import { useState } from 'react';
import { api, read, type Schema } from '../api/client';
import { loadLog, loadPeople, loadReports, loadSubjects } from '../api/requests';
import { Button, Choice, Confirm, Dialog, Empty, Field, Loaded, Page, Problem, Row, Section, Sheet, Toggle } from '../components/ui';
import { useSession } from '../hooks/profile';
import { navigate } from '../hooks/router';
import { useAction } from '../hooks/useAction';
import { useResource, type Resource } from '../hooks/useResource';
import { formatDate, formatTime } from '../utils/format';
import { actionLabel } from '../utils/actions';
import { TextForm } from './ProfilePage';

type Tab = 'people' | 'labs' | 'reports' | 'log';

export function AdminPage() {
  const { profile } = useSession();
  const [tab, setTab] = useState<Tab>('people');
  if (!profile.admin) {
    return (
      <Page title="Керування" back="profile">
        <Problem message="Цей розділ доступний лише координаторам групи." />
      </Page>
    );
  }
  return (
    <Page
      title="Керування"
      back="profile"
      action={
        <Button tone="plain" onClick={() => navigate('schedule/edit')}>
          Розклад
        </Button>
      }
    >
      <Choice<Tab>
        label="Розділ"
        value={tab}
        onChange={setTab}
        options={[
          { value: 'people', label: 'Студенти' },
          { value: 'labs', label: 'Роботи' },
          { value: 'reports', label: 'Звернення' },
          { value: 'log', label: 'Журнал дій' },
        ]}
      />
      <div className="mt-4">
        {tab === 'people' && <People />}
        {tab === 'labs' && <Labs />}
        {tab === 'reports' && <Reports />}
        {tab === 'log' && <Log />}
      </div>
    </Page>
  );
}

function People() {
  const { profile } = useSession();
  const people = useResource('people', loadPeople);
  const [chosen, setChosen] = useState<number>();
  const [adding, setAdding] = useState(false);
  const { busy, run } = useAction();
  const person = people.data?.find((item) => item.id === chosen);
  const label = (item: Schema['Person']) =>
    [item.owner ? 'Власник' : item.coordinator && 'Координатор', !item.registered && 'без Telegram', item.blocked && 'доступ обмежено'].filter(Boolean).join(', ');
  return (
    <>
      <Button tone="plain" className="mb-3 w-full" onClick={() => setAdding(true)}>
        Додати студента
      </Button>
      <Loaded resource={people}>
        {(list) => (
          <Sheet>
            {list.map((item) => (
              <Row key={item.id} title={item.name} note={label(item)} onClick={() => setChosen(item.id)} />
            ))}
          </Sheet>
        )}
      </Loaded>
      <Dialog title="Новий студент" open={adding} onClose={() => setAdding(false)}>
        <p className="mb-3 text-muted">Для студента, який ще не користується ботом. Під час реєстрації з тим самим ім’ям він отримає цей запис.</p>
        <TextForm
          label="Прізвище та ім’я"
          initial=""
          action="Додати"
          busy={busy}
          onSave={async (name) => {
            const act = async () => {
              await read(api.POST('/api/admin/students', { body: { name } }));
              await people.reload();
            };
            if (await run(act, 'Студента додано')) setAdding(false);
          }}
        />
      </Dialog>
      <Dialog title={person?.name ?? ''} open={person !== undefined} onClose={() => setChosen(undefined)}>
        {person && <PersonControls key={person.id} person={person} owner={profile.owner} people={people} onClose={() => setChosen(undefined)} />}
      </Dialog>
      {profile.owner && <Maintenance />}
    </>
  );
}

const roles: { value: Schema['Role']; label: string }[] = [
  { value: '', label: 'Без посади' },
  { value: 'headman', label: 'Староста' },
  { value: 'deputy', label: 'Заступник старости' },
  { value: 'organizer', label: 'Профорг' },
];

function PersonControls({ person, owner, people, onClose }: { person: Schema['Person']; owner: boolean; people: Resource<Schema['Person'][]>; onClose: () => void }) {
  const { busy, run } = useAction();
  const [deleting, setDeleting] = useState(false);
  const params = { path: { id: person.id } };
  const change = (act: () => Promise<unknown>, done: string) =>
    run(async () => {
      await act();
      await people.reload();
    }, done);
  return (
    <>
      <TextForm label="Ім’я" initial={person.name} action="Перейменувати" busy={busy} onSave={async (name) => void (await change(() => read(api.PATCH('/api/admin/students/{id}', { params, body: { name } })), 'Збережено'))} />
      {owner && !person.owner && person.registered && (
        <Section title="Права координатора">
          <Sheet>
            <Toggle
              label="Керує чергами та групою"
              checked={person.coordinator}
              disabled={busy}
              onChange={(enabled) => void change(() => read(api.PUT('/api/admin/coordinators/{id}', { params, body: { enabled } })), 'Збережено')}
            />
          </Sheet>
          {person.coordinator && (
            <select
              aria-label="Посада"
              value={person.role}
              disabled={busy}
              onChange={(event) => void change(() => read(api.PUT('/api/admin/coordinators/{id}', { params, body: { enabled: true, role: event.target.value as Schema['Role'] } })), 'Збережено')}
              className="mt-2 min-h-12 w-full rounded-xl bg-sheet px-3"
            >
              {roles.map((role) => (
                <option key={role.value} value={role.value}>
                  {role.label}
                </option>
              ))}
            </select>
          )}
        </Section>
      )}
      {!person.coordinator && !person.owner && (
        <Section title="Доступ">
          {person.blocked ? (
            <Button tone="plain" className="w-full" disabled={busy} onClick={() => void change(() => read(api.DELETE('/api/admin/students/{id}/ban', { params })), 'Доступ відновлено')}>
              Відновити доступ
            </Button>
          ) : (
            <>
              <p className="mb-2 text-sm text-muted">Студент утратить місця в чергах.</p>
              <div className="grid grid-cols-3 gap-2">
                {[
                  { days: 1, label: 'На день' },
                  { days: 7, label: 'На тиждень' },
                  { days: 0, label: 'Безстроково' },
                ].map(({ days, label }) => (
                  <Button key={days} tone="danger" className="px-1 text-sm" disabled={busy} onClick={() => void change(() => read(api.POST('/api/admin/students/{id}/ban', { params, body: { days } })), 'Доступ обмежено')}>
                    {label}
                  </Button>
                ))}
              </div>
            </>
          )}
          <Button tone="danger" className="mt-3 w-full" onClick={() => setDeleting(true)}>
            Вилучити зі списку
          </Button>
        </Section>
      )}
      <Confirm
        title="Вилучити зі списку?"
        text={`${person.name} зникне зі складу групи. Історія та оцінки збережуться до повторної реєстрації.`}
        action="Вилучити"
        open={deleting}
        busy={busy}
        onClose={() => setDeleting(false)}
        onConfirm={() =>
          void change(() => read(api.DELETE('/api/admin/students/{id}', { params })), 'Студента вилучено').then((done) => {
            if (done) onClose();
            else setDeleting(false);
          })
        }
      />
    </>
  );
}

function Maintenance() {
  const { busy, run } = useAction();
  const set = (enabled: boolean, done: string) => void run(async () => void (await read(api.PUT('/api/admin/maintenance', { body: { enabled } }))), done);
  return (
    <Section title="Технічні роботи">
      <p className="mb-3 text-muted">Студенти тимчасово не зможуть увійти. Місця в чергах збережуться.</p>
      <div className="grid grid-cols-2 gap-2">
        <Button tone="danger" disabled={busy} onClick={() => set(true, 'Доступ студентів призупинено')}>
          Почати
        </Button>
        <Button tone="plain" disabled={busy} onClick={() => set(false, 'Доступ відновлено')}>
          Завершити
        </Button>
      </div>
    </Section>
  );
}

function Labs() {
  const subjects = useResource('subjects', loadSubjects);
  const [editing, setEditing] = useState<{ subject: Schema['Subject']; lab?: Schema['SubjectLab'] }>();
  return (
    <>
      <Loaded resource={subjects}>
        {(list) =>
          list.map((subject) => (
            <Section
              key={subject.id}
              title={subject.name}
              action={
                <Button tone="plain" onClick={() => setEditing({ subject })}>
                  Додати
                </Button>
              }
            >
              {subject.labs.length ? (
                <Sheet>
                  {subject.labs.map((lab) => (
                    <Row key={lab.number} title={`ЛР ${lab.number}`} note={`${lab.title ? `${lab.title}, ` : ''}до ${lab.maxMinutes} хв`} onClick={() => setEditing({ subject, lab })} />
                  ))}
                </Sheet>
              ) : (
                <Empty>Робіт ще немає.</Empty>
              )}
            </Section>
          ))
        }
      </Loaded>
      <Dialog title={editing?.lab ? `Лабораторна ${editing.lab.number}` : 'Нова лабораторна'} open={editing !== undefined} onClose={() => setEditing(undefined)}>
        {editing && <LabForm subject={editing.subject} lab={editing.lab} onReload={subjects.reload} onClose={() => setEditing(undefined)} />}
      </Dialog>
    </>
  );
}

function LabForm({ subject, lab, onReload, onClose }: { subject: Schema['Subject']; lab?: Schema['SubjectLab']; onReload: () => Promise<void>; onClose: () => void }) {
  const [number, setNumber] = useState(String(lab?.number ?? Math.max(0, ...subject.labs.map((item) => item.number)) + 1));
  const [title, setTitle] = useState(lab?.title ?? '');
  const [minutes, setMinutes] = useState(String(lab?.maxMinutes ?? 20));
  const { busy, run } = useAction();
  const finish = async (act: () => Promise<unknown>, done: string) => {
    const saved = await run(async () => {
      await act();
      await onReload();
    }, done);
    if (saved) onClose();
  };
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        const body = { subjectId: subject.id, number: Number(number), title, minMinutes: lab?.minMinutes ?? 0, maxMinutes: Number(minutes) };
        void finish(() => read(api.PUT('/api/admin/labs', { body })), 'Збережено');
      }}
    >
      {!lab && <Field label="Номер" value={number} onChange={setNumber} inputMode="numeric" />}
      <Field label="Назва" value={title} onChange={setTitle} />
      <Field label="Найбільше хвилин на здачу" value={minutes} onChange={setMinutes} inputMode="numeric" />
      <Button type="submit" className="w-full" disabled={busy || !/^\d{1,3}$/.test(number) || !/^\d{1,3}$/.test(minutes)}>
        Зберегти
      </Button>
      {lab && (
        <Button
          tone="danger"
          className="mt-2 w-full"
          disabled={busy}
          onClick={() => void finish(() => read(api.DELETE('/api/admin/labs/{subject}/{number}', { params: { path: { subject: subject.id, number: lab.number } } })), 'Лабораторну вилучено')}
        >
          Вилучити
        </Button>
      )}
    </form>
  );
}

function Reports() {
  const reports = useResource('reports', loadReports);
  const [chosen, setChosen] = useState<Schema['Report']>();
  const [reply, setReply] = useState('');
  const { busy, run } = useAction();
  const close = async () => {
    if (!chosen) return;
    const act = async () => {
      await read(api.POST('/api/admin/reports/{id}/close', { params: { path: { id: chosen.id } }, body: { reply } }));
      await reports.reload();
    };
    if (await run(act, 'Звернення закрито')) setChosen(undefined);
  };
  return (
    <>
      <Loaded resource={reports}>
        {(list) =>
          list.length ? (
            <Sheet>
              {list.map((item) => (
                <Row
                  key={item.id}
                  title={item.text}
                  note={`${item.name}, ${formatDate(item.at)}`}
                  onClick={() => {
                    setReply('');
                    setChosen(item);
                  }}
                />
              ))}
            </Sheet>
          ) : (
            <Empty>Нових звернень немає.</Empty>
          )
        }
      </Loaded>
      <Dialog title={chosen ? `Звернення №${chosen.id}` : ''} open={chosen !== undefined} onClose={() => setChosen(undefined)}>
        <p className="mb-4 whitespace-pre-line">{chosen?.text}</p>
        <Field label="Відповідь" value={reply} onChange={setReply} multiline hint="Бот надішле її автору. Можна закрити й без відповіді." />
        <Button className="w-full" disabled={busy} onClick={() => void close()}>
          {reply.trim() ? 'Відповісти й закрити' : 'Закрити без відповіді'}
        </Button>
      </Dialog>
    </>
  );
}

function Log() {
  const log = useResource('log', loadLog);
  return (
    <Loaded resource={log}>
      {(events) =>
        events.length ? (
          <Sheet>
            {events.map((event) => (
              <Row key={event.id} title={actionLabel(event.action)} note={`${event.actor || 'Система'}, ${formatDate(event.at)} ${formatTime(event.at)}. ${event.details}`} />
            ))}
          </Sheet>
        ) : (
          <Empty>Дій ще не було.</Empty>
        )
      }
    </Loaded>
  );
}
