import { useState } from 'react';
import { api, read, type Schema } from '../api/client';
import { loadGroup } from '../api/requests';
import { Button, Choice, Dialog, Field, Loaded, Page, Row, Section, Sheet, Toggle } from '../components/ui';
import { useSession } from '../hooks/profile';
import { navigate } from '../hooks/router';
import { useAction } from '../hooks/useAction';
import { useResource } from '../hooks/useResource';
import { initData } from '../utils/telegram';

export function ProfilePage({ onTour }: { onTour: () => void }) {
  const { profile, setProfile } = useSession();
  const group = useResource('group', loadGroup);
  const [dialog, setDialog] = useState<'name' | 'report' | null>(null);
  const { busy, run } = useAction();
  const close = () => setDialog(null);
  const saveSettings = (change: Schema['SettingsChange']) =>
    void run(async () => setProfile({ ...profile, settings: await read(api.PATCH('/api/settings', { body: change })) }), 'Збережено');

  const logout = async () => {
    if (await run(async () => void (await read(api.DELETE('/api/auth'))))) window.location.assign('/app/');
  };

  return (
    <Page title="Профіль">
      <div data-tour="account">
        <Sheet>
          <Row title={profile.name} note={[profile.group, profile.title].filter(Boolean).join(', ')} end={<span className="font-semibold text-ink">Змінити</span>} onClick={() => setDialog('name')} />
          <Row title="Історія здач" onClick={() => navigate('profile/history')} />
          <Row title="Опитування" onClick={() => navigate('polls')} />
          {profile.admin && <Row title="Керування групою" note="Студенти, розклад, лабораторні, звернення" onClick={() => navigate('admin')} />}
        </Sheet>
      </div>

      <div data-tour="subgroup">
        <Section title="Підгрупа">
          <Choice
            label="Підгрупа"
            value={profile.subgroup}
            options={[
              { value: 1, label: 'Перша' },
              { value: 2, label: 'Друга' },
            ]}
            onChange={(subgroup) => void run(async () => setProfile(await read(api.PATCH('/api/me', { body: { subgroup } }))), 'Збережено')}
          />
        </Section>
      </div>

      <div data-tour="notifications">
        <Section title="Сповіщення від бота">
          <Sheet>
            <Toggle label="Розклад на завтра" note="Щодня о 17:00" checked={profile.settings.schedule} disabled={busy} onChange={(schedule) => saveSettings({ schedule })} />
            <Toggle label="Збіги бажань обміну" checked={profile.settings.swaps} disabled={busy} onChange={(swaps) => saveSettings({ swaps })} />
            <Toggle label="Нездані лабораторні" note="Щонеділі о 18:00" checked={profile.settings.labs} disabled={busy} onChange={(labs) => saveSettings({ labs })} />
          </Sheet>
          <p className="mt-2 text-sm text-muted">Виклик до здачі та пропозиції обміну приходять завжди.</p>
        </Section>
      </div>

      <Section title={`Група ${profile.group}`}>
        <Loaded resource={group}>
          {({ members }) => (
            <Sheet>
              {members.map((member, index) => (
                <Row
                  key={index}
                  title={member.me ? `${member.name} (ви)` : member.name}
                  note={member.role}
                  end={member.subgroup > 0 && <span className="text-sm text-muted">{member.subgroup} підгрупа</span>}
                />
              ))}
            </Sheet>
          )}
        </Loaded>
      </Section>

      <div data-tour="help" className="mt-7 grid gap-3">
        <Button tone="plain" onClick={onTour}>
          Як користуватися застосунком
        </Button>
        <Button tone="plain" onClick={() => setDialog('report')}>
          Повідомити про помилку
        </Button>
      </div>
      {!initData() && (
        <Button tone="plain" className="mt-3 w-full" disabled={busy} onClick={() => void logout()}>
          Вийти
        </Button>
      )}

      <Dialog title="Ваше ім’я" open={dialog === 'name'} onClose={close}>
        <TextForm
          label="Прізвище та ім’я"
          initial={profile.name}
          action="Зберегти"
          busy={busy}
          onSave={async (name) => {
            if (await run(async () => setProfile(await read(api.PATCH('/api/me', { body: { name } }))), 'Збережено')) {
              close();
              void group.reload();
            }
          }}
        />
      </Dialog>
      <Dialog title="Що не працює?" open={dialog === 'report'} onClose={close}>
        <TextForm
          label="Опишіть, що натискали і що сталося"
          initial=""
          action="Надіслати"
          multiline
          busy={busy}
          onSave={async (text) => {
            if (await run(async () => void (await read(api.POST('/api/reports', { body: { text } }))), 'Звернення надіслано')) close();
          }}
        />
      </Dialog>
    </Page>
  );
}

export function TextForm({ label, initial, action, busy, multiline, onSave }: { label: string; initial: string; action: string; busy: boolean; multiline?: boolean; onSave: (text: string) => Promise<void> }) {
  const [text, setText] = useState(initial);
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        void onSave(text);
      }}
    >
      <Field label={label} value={text} onChange={setText} multiline={multiline} />
      <Button type="submit" className="w-full" disabled={busy || !text.trim()}>
        {action}
      </Button>
    </form>
  );
}
