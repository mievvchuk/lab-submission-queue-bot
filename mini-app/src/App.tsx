import { useCallback, useEffect, useMemo, useState } from 'react';
import { ApiError, login, type Schema } from './api/client';
import { TabBar } from './components/TabBar';
import { Page, Problem } from './components/ui';
import { SessionContext } from './hooks/profile';
import { useRoute } from './hooks/router';
import { AdminPage } from './pages/AdminPage';
import { HistoryPage } from './pages/HistoryPage';
import { HomePage } from './pages/HomePage';
import { JournalPage } from './pages/JournalPage';
import { LoginPage } from './pages/LoginPage';
import { PollsPage } from './pages/PollsPage';
import { ProfilePage } from './pages/ProfilePage';
import { QueuePage } from './pages/QueuePage';
import { QueuesPage } from './pages/QueuesPage';
import { RegisterPage } from './pages/RegisterPage';
import { ScheduleEditPage } from './pages/ScheduleEditPage';
import { SchedulePage } from './pages/SchedulePage';

export function App() {
  const [profile, setProfile] = useState<Schema['Profile']>();
  const [error, setError] = useState<ApiError>();
  const start = useCallback(async () => {
    try {
      const loaded = await login();
      setError(undefined);
      setProfile(loaded);
    } catch (reason) {
      setError(reason instanceof ApiError ? reason : new ApiError('Не вдалося відкрити застосунок. Спробуйте ще раз.', 'internal'));
    }
  }, []);
  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect -- стан змінюється після відповіді сервера.
    void start();
  }, [start]);
  const session = useMemo(() => (profile ? { profile, setProfile } : null), [profile]);

  if (session) {
    return (
      <SessionContext value={session}>
        <Screen />
      </SessionContext>
    );
  }
  if (error?.code === 'registration_required') return <RegisterPage onDone={setProfile} />;
  if (error?.code === 'login') return <LoginPage message={error.message} />;
  return (
    <Page title="Черга лабораторних">
      {error ? (
        <Problem message={error.message} onRetry={error.code === 'unauthorized' || error.code === 'blocked' ? undefined : () => void start()} />
      ) : (
        <p role="status" className="text-muted">
          Входимо…
        </p>
      )}
    </Page>
  );
}

function Screen() {
  const [section = '', id] = useRoute();
  const queueID = Number(id);
  switch (section) {
    case 'queues':
      return (
        <>
          {queueID > 0 ? <QueuePage key={queueID} id={queueID} /> : <QueuesPage />}
          <TabBar current="queues" />
        </>
      );
    case 'journal':
      return (
        <>
          <JournalPage subjectKey={id && decodeURIComponent(id)} />
          <TabBar current="journal" />
        </>
      );
    case 'profile':
      return (
        <>
          {id === 'history' ? <HistoryPage /> : <ProfilePage />}
          <TabBar current="profile" />
        </>
      );
    case 'admin':
      return (
        <>
          <AdminPage />
          <TabBar current="profile" />
        </>
      );
    case 'polls':
      return (
        <>
          <PollsPage />
          <TabBar current="" />
        </>
      );
    case 'schedule':
      return (
        <>
          {id === 'edit' ? <ScheduleEditPage /> : <SchedulePage />}
          <TabBar current="" />
        </>
      );
    default:
      return (
        <>
          <HomePage />
          <TabBar current="" />
        </>
      );
  }
}
