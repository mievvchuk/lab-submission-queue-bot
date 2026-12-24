import { useState } from 'react';
import { api, read } from '../api/client';
import { Button, Choice, Page, Problem } from '../components/ui';
import { useSession } from '../hooks/profile';
import { useAction } from '../hooks/useAction';
import { ReplacementsEditor } from './ReplacementsEditor';
import { SaturdaysEditor } from './SaturdaysEditor';
import { TimetableEditor } from './TimetableEditor';

type Tab = 'replacements' | 'timetable' | 'saturdays';

export function ScheduleEditPage() {
  const { profile } = useSession();
  const [tab, setTab] = useState<Tab>('replacements');
  if (!profile.admin) {
    return (
      <Page title="Зміни в розкладі" back="schedule">
        <Problem message="Цей розділ доступний лише координаторам групи." />
      </Page>
    );
  }
  return (
    <Page title="Зміни в розкладі" back="schedule">
      <div data-tour="schedule-tabs">
        <Choice<Tab>
          label="Розділ"
          value={tab}
          onChange={setTab}
          options={[
            { value: 'replacements', label: 'Заміни' },
            { value: 'timetable', label: 'Постійний' },
            { value: 'saturdays', label: 'Суботи' },
          ]}
        />
      </div>
      <div className="mt-4">
        {tab === 'replacements' && <ReplacementsEditor />}
        {tab === 'timetable' && <TimetableEditor />}
        {tab === 'saturdays' && <SaturdaysEditor />}
      </div>
    </Page>
  );
}

/** Зміни видно одразу, а повідомлення група отримує лише після цієї кнопки. */
export function AnnounceButton({ date }: { date: string }) {
  const { busy, run } = useAction();
  const announce = () => run(async () => void (await read(api.POST('/api/admin/schedule/{date}/announce', { params: { path: { date } } }))), 'Групу повідомлено');
  return (
    <Button tone="plain" className="mt-4 w-full" disabled={busy} onClick={() => void announce()}>
      Повідомити групу
    </Button>
  );
}
