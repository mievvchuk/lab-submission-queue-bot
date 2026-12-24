import { useState } from 'react';
import { Button, Field } from '../components/ui';

/** Назва предмета та його викладач. Якщо предмет уже відомий, питаємо лише викладача. */
export function ProposalForm({ subject, action, busy, onSave }: { subject?: string; action: string; busy: boolean; onSave: (name: string, teacher: string) => Promise<void> }) {
  const [name, setName] = useState('');
  const [teacher, setTeacher] = useState('');
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        void onSave(subject ?? name, teacher);
      }}
    >
      {subject === undefined && <Field label="Назва предмета" value={name} onChange={setName} />}
      <Field label="Викладач" value={teacher} onChange={setTeacher} hint="Прізвище та ініціали." />
      <Button type="submit" className="w-full" disabled={busy || !teacher.trim() || (subject === undefined && !name.trim())}>
        {action}
      </Button>
    </form>
  );
}
