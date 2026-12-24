import { useState } from 'react';
import { api, read, type Schema } from '../api/client';
import { Button, Choice, Field, Page } from '../components/ui';
import { useAction } from '../hooks/useAction';

export function RegisterPage({ onDone }: { onDone: (profile: Schema['Profile']) => void }) {
  const [name, setName] = useState('');
  const [subgroup, setSubgroup] = useState(1);
  const { busy, run } = useAction();
  const submit = () =>
    run(async () => {
      const profile = await read(api.POST('/api/me', { body: { name } }));
      // Ім'я вже збережено, тож помилка підгрупи не має повертати до реєстрації: її можна змінити у профілі.
      onDone(await read(api.PATCH('/api/me', { body: { subgroup } })).catch(() => profile));
    }, 'Вітаємо!');
  return (
    <Page title="Знайомство">
      <form
        onSubmit={(event) => {
          event.preventDefault();
          void submit();
        }}
      >
        <Field label="Прізвище та ім’я" value={name} onChange={setName} hint="Як у списку групи, наприклад: Петренко Іван" />
        <p className="mb-1 font-medium">Підгрупа</p>
        <Choice label="Підгрупа" value={subgroup} onChange={setSubgroup} options={[{ value: 1, label: 'Перша' }, { value: 2, label: 'Друга' }]} />
        <Button type="submit" className="mt-6 w-full" disabled={busy || !name.trim()}>
          Зареєструватися
        </Button>
      </form>
    </Page>
  );
}
