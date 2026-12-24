import { useState } from 'react';
import { api, read, type Schema } from '../api/client';
import { loadProposals, loadSubjects } from '../api/requests';
import { Button, Confirm, Dialog, Field, Loaded, Row, Section, Sheet } from '../components/ui';
import { useSession } from '../hooks/profile';
import { useAction } from '../hooks/useAction';
import { useResource } from '../hooks/useResource';
import { TextForm } from './ProfilePage';
import { ProposalForm } from './ProposalForm';

type Subject = Schema['Subject'];
type Editing = { kind: 'new' } | { kind: 'subject'; id: number } | { kind: 'lab'; subject: Subject; lab?: Schema['SubjectLab'] };

/** Предмети, їхні викладачі та лабораторні. */
export function SubjectsEditor() {
  const { profile } = useSession();
  const subjects = useResource('subjects', loadSubjects);
  const [editing, setEditing] = useState<Editing>();
  const { busy, run } = useAction();
  const close = () => setEditing(undefined);
  const chosen = editing?.kind === 'subject' ? subjects.data?.find((item) => item.id === editing.id) : undefined;
  return (
    <>
      <Button tone="plain" className="w-full" onClick={() => setEditing({ kind: 'new' })}>
        Додати предмет
      </Button>
      {profile.owner && <Proposals onChange={subjects.reload} />}
      <Loaded resource={subjects}>
        {(list) =>
          [...list.filter((item) => !item.archived), ...list.filter((item) => item.archived)].map((subject) => (
            <Section
              key={subject.id}
              title={subject.name}
              action={
                <Button tone="plain" onClick={() => setEditing({ kind: 'subject', id: subject.id })}>
                  Налаштувати
                </Button>
              }
            >
              {subject.archived ? (
                <p className="text-muted">В архіві: нових черг немає, оцінки збережено.</p>
              ) : (
                <Sheet>
                  {subject.labs.map((lab) => (
                    <Row key={lab.number} title={`ЛР ${lab.number}`} note={`${lab.title ? `${lab.title}, ` : ''}до ${lab.maxMinutes} хв`} onClick={() => setEditing({ kind: 'lab', subject, lab })} />
                  ))}
                  <Row title={<span className="font-semibold text-ink">Додати лабораторну</span>} onClick={() => setEditing({ kind: 'lab', subject })} />
                </Sheet>
              )}
            </Section>
          ))
        }
      </Loaded>
      <Dialog title="Новий предмет" open={editing?.kind === 'new'} onClose={close}>
        <ProposalForm
          action="Додати"
          busy={busy}
          onSave={async (name, teacher) => {
            const act = async () => {
              await read(api.POST('/api/admin/subjects', { body: { name, teacher } }));
              await subjects.reload();
            };
            if (await run(act, 'Предмет додано')) close();
          }}
        />
      </Dialog>
      <Dialog title={chosen?.name ?? ''} open={chosen !== undefined} onClose={close}>
        {chosen && <SubjectForm key={chosen.name} subject={chosen} owner={profile.owner} onReload={subjects.reload} onClose={close} />}
      </Dialog>
      <Dialog title={editing?.kind === 'lab' && editing.lab ? `Лабораторна ${editing.lab.number}` : 'Нова лабораторна'} open={editing?.kind === 'lab'} onClose={close}>
        {editing?.kind === 'lab' && <LabForm subject={editing.subject} lab={editing.lab} onReload={subjects.reload} onClose={close} />}
      </Dialog>
    </>
  );
}

function Proposals({ onChange }: { onChange: () => Promise<void> }) {
  const proposals = useResource('proposals', loadProposals);
  const { busy, run } = useAction();
  if (!proposals.data?.length) return null;
  const decide = (id: string, approve: boolean) =>
    void run(
      async () => {
        await read(
          api.POST('/api/admin/proposals/{id}', {
            params: { path: { id } },
            body: { approve },
          }),
        );
        await Promise.all([proposals.reload(), onChange()]);
      },
      approve ? 'Додано' : 'Пропозицію відхилено',
    );
  return (
    <Section title="Пропозиції студентів">
      <Sheet>
        {proposals.data.map((item) => (
          <li key={item.id} className="py-3">
            <p className="font-medium">
              {item.subject}: {item.teacher}
            </p>
            <p className="text-sm text-muted">
              {item.name}, {item.subjectId ? 'новий викладач' : 'новий предмет'}
            </p>
            <div className="mt-2 grid grid-cols-2 gap-2">
              <Button disabled={busy} onClick={() => decide(item.id, true)}>
                Прийняти
              </Button>
              <Button tone="plain" disabled={busy} onClick={() => decide(item.id, false)}>
                Відхилити
              </Button>
            </div>
          </li>
        ))}
      </Sheet>
    </Section>
  );
}

function SubjectForm({ subject, owner, onReload, onClose }: { subject: Subject; owner: boolean; onReload: () => Promise<void>; onClose: () => void }) {
  const { busy, run } = useAction();
  const [asking, setAsking] = useState<'archive' | 'delete'>();
  const params = { path: { id: subject.id } };
  const change = (act: () => Promise<unknown>, done: string) =>
    run(async () => {
      await act();
      await onReload();
    }, done);
  const update = (body: Schema['SubjectChange'], done: string) => change(() => read(api.PATCH('/api/admin/subjects/{id}', { params, body })), done);
  return (
    <>
      {owner && <TextForm label="Назва" initial={subject.name} action="Перейменувати" busy={busy} onSave={async (name) => void (await update({ name }, 'Збережено'))} />}
      <Section title="Викладачі">
        <Sheet>
          {subject.teachers.map((teacher) => (
            <Row
              key={teacher.id}
              title={teacher.name}
              note={teacher.subgroup > 0 && `${teacher.subgroup} підгрупа`}
              end={
                owner &&
                subject.teachers.length > 1 && (
                  <Button
                    tone="danger"
                    disabled={busy}
                    onClick={() =>
                      void change(
                        () =>
                          read(
                            api.DELETE('/api/admin/subjects/{id}/teachers/{teacher}', {
                              params: {
                                path: { id: subject.id, teacher: teacher.id },
                              },
                            }),
                          ),
                        'Викладача відкріплено',
                      )
                    }
                  >
                    Прибрати
                  </Button>
                )
              }
            />
          ))}
        </Sheet>
        <div className="mt-4">
          <TextForm
            key={subject.teachers.length}
            label="Новий викладач"
            initial=""
            action="Додати викладача"
            busy={busy}
            onSave={async (name) =>
              void (await change(
                () =>
                  read(
                    api.POST('/api/admin/subjects/{id}/teachers', {
                      params,
                      body: { name },
                    }),
                  ),
                'Викладача додано',
              ))
            }
          />
        </div>
      </Section>
      <div className="mt-7 grid gap-2">
        {subject.archived ? (
          <Button tone="plain" disabled={busy} onClick={() => void update({ archived: false }, 'Предмет повернуто')}>
            Повернути з архіву
          </Button>
        ) : (
          <Button tone="danger" onClick={() => setAsking('archive')}>
            Перенести в архів
          </Button>
        )}
        {owner && subject.archived && (
          <Button tone="danger" onClick={() => setAsking('delete')}>
            Видалити предмет
          </Button>
        )}
      </div>
      <Confirm
        title="Перенести в архів?"
        text="Відкриті черги предмета закриються, нових не буде. Оцінки та історія залишаться. Предмет можна повернути."
        action="Перенести"
        open={asking === 'archive'}
        busy={busy}
        onClose={() => setAsking(undefined)}
        onConfirm={() => void update({ archived: true }, 'Предмет в архіві').then((done) => done && onClose())}
      />
      <Confirm
        title="Видалити предмет?"
        text="Предмет і перелік його лабораторних зникнуть. Повернути їх не вийде."
        action="Видалити"
        open={asking === 'delete'}
        busy={busy}
        onClose={() => setAsking(undefined)}
        onConfirm={() => void change(() => read(api.DELETE('/api/admin/subjects/{id}', { params })), 'Предмет видалено').then((done) => done && onClose())}
      />
    </>
  );
}

function LabForm({ subject, lab, onReload, onClose }: { subject: Subject; lab?: Schema['SubjectLab']; onReload: () => Promise<void>; onClose: () => void }) {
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
        const body = {
          subjectId: subject.id,
          number: Number(number),
          title,
          minMinutes: lab?.minMinutes ?? 0,
          maxMinutes: Number(minutes),
        };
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
          onClick={() =>
            void finish(
              () =>
                read(
                  api.DELETE('/api/admin/labs/{subject}/{number}', {
                    params: {
                      path: { subject: subject.id, number: lab.number },
                    },
                  }),
                ),
              'Лабораторну вилучено',
            )
          }
        >
          Вилучити
        </Button>
      )}
    </form>
  );
}
