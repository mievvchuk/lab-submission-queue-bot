import { useState } from 'react';
import { api, read, type Schema } from '../api/client';
import { loadLog, loadPeople, loadReports } from '../api/requests';
import { Button, Choice, Confirm, Dialog, Empty, Field, Loaded, Page, Problem, Row, Section, Sheet, Toggle } from '../components/ui';
import { useSession } from '../hooks/profile';
import { navigate } from '../hooks/router';
import { useAction } from '../hooks/useAction';
import { useResource, type Resource } from '../hooks/useResource';
import { formatDate, formatTime } from '../utils/format';
import { actionLabel } from '../utils/actions';
import { TextForm } from './ProfilePage';
import { SubjectsEditor } from './SubjectsEditor';

type Tab = 'people' | 'subjects' | 'reports' | 'log';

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
      <div data-tour="admin-tabs">
        <Choice<Tab>
          label="Розділ"
          value={tab}
          onChange={setTab}
          options={[
            { value: 'people', label: 'Студенти' },
            { value: 'subjects', label: 'Предмети' },
            { value: 'reports', label: 'Звернення' },
            { value: 'log', label: 'Дії' },
          ]}
        />
      </div>
      <div className="mt-4">
        {tab === 'people' && <People />}
        {tab === 'subjects' && <SubjectsEditor />}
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
      {profile.owner && (
        <div data-tour="announcement">
          <Announcement />
        </div>
      )}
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
  const [until, setUntil] = useState('');
  const [notify, setNotify] = useState(true);
  const set = (enabled: boolean, done: string) =>
    void run(async () => void (await read(api.PUT('/api/admin/maintenance', { body: { enabled, until: enabled ? until : '', notify } }))), done);
  return (
    <Section title="Технічні роботи">
      <p className="mb-3 text-muted">Студенти тимчасово не зможуть увійти. Місця в чергах збережуться.</p>
      <Field label="Орієнтовно до" type="time" value={until} onChange={setUntil} />
      <ul className="mb-3">
        <Toggle label="Повідомити групу" checked={notify} onChange={setNotify} />
      </ul>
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

function Announcement() {
  const { busy, run } = useAction();
  const [text, setText] = useState('');
  const [asking, setAsking] = useState(false);
  const send = async () => {
    if (await run(async () => void (await read(api.POST('/api/admin/announcements', { body: { text } }))), 'Повідомлення надіслано')) setText('');
    setAsking(false);
  };
  return (
    <Section title="Повідомлення групі">
      <Field label="Текст" value={text} onChange={setText} multiline />
      <Button className="w-full" disabled={busy || !text.trim()} onClick={() => setAsking(true)}>
        Надіслати
      </Button>
      <Confirm title="Надіслати всій групі?" text="Повідомлення отримає кожен студент. Скасувати його не вийде." action="Надіслати всім" open={asking} busy={busy} onClose={() => setAsking(false)} onConfirm={() => void send()} />
    </Section>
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
        {chosen?.photo && <p className="mb-4 text-sm text-muted">Фото можна відкрити кнопкою під цим зверненням у чаті з ботом.</p>}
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
