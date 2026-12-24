import { useCallback, useEffect, useMemo, useState } from 'react';
import { ApiError, login, type Schema } from './api/client';
import { TabBar } from './components/TabBar';
import { Tour } from './components/Tour';
import { Page, Problem } from './components/ui';
import { SessionContext, useSession } from './hooks/profile';
import { useRoute } from './hooks/router';
import { AdminPage } from './pages/AdminPage';
import { ExamplePage } from './pages/ExamplePage';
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
import { isTourSeen, markTourSeen, tourSteps } from './utils/tour';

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
        <Main />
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

/** Під час інструкції сторінку обирає крок, а адреса не змінюється: після завершення студент лишається там, де був. */
function Main() {
  const { profile } = useSession();
  const route = useRoute();
  const [step, setStep] = useState(() => (route.length === 0 && !isTourSeen() ? 0 : null));
  if (step === null) return <Screen route={route} onTour={() => setStep(0)} />;
  const steps = tourSteps(profile);
  return (
    <>
      <Screen route={steps[step]?.screen.split('/') ?? route} onTour={() => undefined} />
      <Tour
        steps={steps}
        index={step}
        onMove={setStep}
        onClose={() => {
          markTourSeen();
          setStep(null);
        }}
      />
    </>
  );
}

function Screen({ route, onTour }: { route: string[]; onTour: () => void }) {
  const [section = '', id] = route;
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
          {id === 'history' ? <HistoryPage /> : <ProfilePage onTour={onTour} />}
          <TabBar current="profile" />
        </>
      );
    case 'example':
      return (
        <>
          <ExamplePage part={id ?? ''} />
          <TabBar current={id === 'journal' ? 'journal' : 'queues'} />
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
