import { useCallback, useState } from 'react';
import { api, read, type Schema } from '../api/client';
import { Button, Dialog, Empty, Field, Loaded, Page, Row, Section, Sheet } from '../components/ui';
import { navigate } from '../hooks/router';
import { useSession } from '../hooks/profile';
import { useAction } from '../hooks/useAction';
import { useResource, type Resource } from '../hooks/useResource';
import { formatAverage, formatGrade } from '../utils/format';

type Journal = Schema['Journal'];
type Subject = Schema['GradeSubject'];

/** Одна клітинка журналу, яку студент відкрив для зміни. */
interface Editing {
  title: string;
  kind: Schema['GradeKind'];
  number: number;
  part: number;
  grade: number | null;
  revision: number | null;
  note: string;
}

export function JournalPage({ subjectKey }: { subjectKey?: string }) {
  const [period, setPeriod] = useState<string>();
  const load = useCallback(() => read(api.GET('/api/grades', { params: { query: { period } } })), [period]);
  const journal = useResource(`grades:${period ?? ''}`, load);
  const subject = journal.data?.subjects.find((item) => item.key === subjectKey);
  if (subject && journal.data) return <SubjectPage subject={subject} period={journal.data.period.id} journal={journal} />;
  return (
    <Page title="Журнал">
      <div data-tour="journal">
        <Loaded resource={journal}>
          {(data) => (
            <>
              {data.periods.length > 1 && (
                <label className="mb-4 block">
                  <span className="sr-only">Семестр</span>
                  <select value={data.period.id} onChange={(event) => setPeriod(event.target.value)} className="min-h-12 w-full rounded-xl bg-sheet px-3 font-medium">
                    {data.periods.map((item) => (
                      <option key={item.id} value={item.id}>
                        {item.label}
                      </option>
                    ))}
                  </select>
                </label>
              )}
              <p className="mb-4 text-muted">{data.periods.length > 1 ? '' : `${data.period.label}. `}Ці оцінки бачите лише ви.</p>
              {data.subjects.length ? (
                <Sheet>
                  {data.subjects.map((item) => (
                    <Row key={item.key} title={item.name} note={summary(item)} onClick={() => navigate(`journal/${encodeURIComponent(item.key)}`)} />
                  ))}
                </Sheet>
              ) : (
                <Empty>Предметів у цьому семестрі ще немає.</Empty>
              )}
            </>
          )}
        </Loaded>
      </div>
    </Page>
  );
}

function summary(subject: Subject) {
  const parts = subject.attestations.map((item) => `${item.number} атестація: ${formatGrade(item.actual ?? item.automatic)}`);
  return parts.join(', ');
}

const controls: Record<Schema['Control'], string> = { '': 'Тип контролю не вказано', exam: 'Екзамен', credit: 'Залік' };

export function SubjectPage({ subject, period, journal }: { subject: Subject; period: string; journal: Resource<Journal> }) {
  const { profile } = useSession();
  const [editing, setEditing] = useState<Editing>();
  const { busy, run } = useAction();
  const setControl = (control: Schema['Control']) =>
    void run(async () => {
      await read(api.PUT('/api/semesters/control', { body: { period, subject: subject.key, control } }));
      await journal.reload();
    }, 'Збережено');
  return (
    <Page title={subject.name} back="journal">
      {profile.owner ? (
        <label className="block">
          <span className="text-sm text-muted">Тип контролю для всієї групи</span>
          <select value={subject.control} disabled={busy} onChange={(event) => setControl(event.target.value as Schema['Control'])} className="mt-1 min-h-12 w-full rounded-xl bg-sheet px-3">
            {Object.entries(controls).map(([value, label]) => (
              <option key={value} value={value}>
                {label}
              </option>
            ))}
          </select>
        </label>
      ) : (
        <p className="text-muted">{controls[subject.control]}</p>
      )}
      {subject.attestations.map((attestation) => (
        <AttestationCard key={attestation.number} subject={subject} attestation={attestation} onEdit={setEditing} />
      ))}
      <Section title="Підсумки">
        <Sheet>
          {subject.results
            .filter((result) => result.kind !== 'attestation')
            .map((result) => (
              <Row
                key={result.kind}
                title={result.title}
                end={<GradeButton label={result.title} grade={result.grade} credit={result.kind === 'credit'} onClick={() => setEditing({ ...result, kind: result.kind as Editing['kind'], part: 1, note: '' })} />}
              />
            ))}
        </Sheet>
      </Section>
      <Dialog title={editing?.title ?? 'Оцінка'} open={editing !== undefined} onClose={() => setEditing(undefined)}>
        {editing && <GradeForm editing={editing} subject={subject.key} period={period} journal={journal} onClose={() => setEditing(undefined)} />}
      </Dialog>
    </Page>
  );
}

function AttestationCard({ subject, attestation, onEdit }: { subject: Subject; attestation: Schema['Attestation']; onEdit: (editing: Editing) => void }) {
  const works = subject.works.filter((work) => work.attestation === attestation.number);
  const result = subject.results.find((item) => item.kind === 'attestation' && item.number === attestation.number);
  return (
    <div data-tour="attestation">
      <Section title={`Атестація ${attestation.number}`} action={<span className="text-sm text-muted tabular-nums">{attestation.filled} з {attestation.total}</span>}>
        <dl className="mb-3 grid grid-cols-2 gap-2">
          <div className="rounded-2xl bg-sheet p-3">
            <dt className="text-sm text-muted">Середнє</dt>
            <dd className="text-2xl font-bold tabular-nums">{formatAverage(attestation.average)}</dd>
          </div>
          <div className="rounded-2xl bg-sheet p-3">
            <dt className="text-sm text-muted">Автоматом</dt>
            <dd className="text-2xl font-bold tabular-nums">{formatGrade(attestation.automatic)}</dd>
          </div>
        </dl>
        <Sheet>
          {works.map((work) => (
            <Row
              key={work.number}
              title={work.title}
              end={
                <span className="flex gap-1.5">
                  {work.cells.map((cell) => {
                    const label = work.cells.length > 1 ? `${work.title}, частина ${cell.part}` : work.title;
                    return (
                      <GradeButton
                        key={cell.part}
                        label={label}
                        grade={cell.grade}
                        optional={cell.optional}
                        onClick={() => onEdit({ title: label, kind: 'lab', number: work.number, part: cell.part, grade: cell.grade, revision: cell.revision, note: cell.note })}
                      />
                    );
                  })}
                </span>
              }
            />
          ))}
          {result && (
            <Row
              title="Отримано насправді"
              note="Оцінка, яку поставив викладач"
              end={<GradeButton label={result.title} grade={result.grade} onClick={() => onEdit({ ...result, kind: 'attestation', part: 1, note: '' })} />}
            />
          )}
        </Sheet>
      </Section>
    </div>
  );
}

function GradeButton({ label, grade, credit, optional, onClick }: { label: string; grade: number | null; credit?: boolean; optional?: boolean; onClick: () => void }) {
  const text = grade === null ? '+' : credit ? (grade === 1 ? 'Зараховано' : 'Не зараховано') : String(grade);
  const spoken = grade === null ? 'оцінки немає, додати' : `${text}, змінити`;
  return (
    <button
      type="button"
      aria-label={`${label}: ${spoken}`}
      onClick={onClick}
      className={`grid h-11 min-w-11 shrink-0 place-items-center rounded-xl px-2 font-bold tabular-nums ${grade === null ? `border border-dashed border-muted/60 font-medium text-muted ${optional ? 'opacity-60' : ''}` : 'bg-wash text-ink'}`}
    >
      {text}
    </button>
  );
}

function GradeForm({ editing, subject, period, journal, onClose }: { editing: Editing; subject: string; period: string; journal: Resource<Journal>; onClose: () => void }) {
  const [note, setNote] = useState(editing.note);
  const { busy, run } = useAction();
  const credit = editing.kind === 'credit';
  const save = async (grade: number | null) => {
    const body = { period, subject, kind: editing.kind, number: editing.number, part: editing.part, grade, revision: editing.revision, note };
    const saved = await run(async () => journal.set(await read(api.PUT('/api/grades', { body }))), grade === null ? 'Оцінку вилучено' : 'Оцінку збережено');
    if (saved) onClose();
    else await journal.reload();
  };
  const options = credit ? [1, 0] : [5, 4, 3, 2, 1, 0];
  return (
    <>
      <div className={`grid gap-2 ${credit ? 'grid-cols-2' : 'grid-cols-6'}`}>
        {options.map((grade) => (
          <button
            key={grade}
            type="button"
            disabled={busy}
            aria-pressed={editing.grade === grade}
            onClick={() => void save(grade)}
            className={`min-h-14 rounded-xl text-lg font-bold tabular-nums disabled:opacity-50 ${editing.grade === grade ? 'bg-ink text-on-ink' : 'bg-sheet'}`}
          >
            {credit ? (grade === 1 ? 'Зараховано' : 'Не зараховано') : grade}
          </button>
        ))}
      </div>
      {editing.kind === 'lab' && (
        <div className="mt-4">
          <Field label="Примітка" value={note} onChange={setNote} hint="Збережеться разом з оцінкою, яку ви оберете." />
        </div>
      )}
      {editing.grade !== null && (
        <Button tone="danger" className="mt-3 w-full" disabled={busy} onClick={() => void save(null)}>
          Вилучити оцінку
        </Button>
      )}
    </>
  );
}
