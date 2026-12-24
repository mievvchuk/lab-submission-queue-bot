import { Page } from '../components/ui';

const failures: Record<string, string> = {
  expired: 'Спроба входу застаріла. Спробуйте ще раз.',
  cancelled: 'Вхід скасовано.',
  unavailable: 'Telegram зараз недоступний. Спробуйте за кілька хвилин.',
  settings: 'Вхід із браузера налаштовано неправильно. Повідомте власника бота або відкрийте застосунок у Telegram.',
};

/** Сторінка входу поза Telegram. Причину невдачі сервер передає в адресі. */
export function LoginPage({ message }: { message: string }) {
  const reason = new URLSearchParams(window.location.search).get('login');
  return (
    <Page title="Черга лабораторних">
      {reason && (
        <p role="alert" className="mb-4 rounded-xl bg-alert-wash px-4 py-3 text-alert">
          {failures[reason] ?? 'Не вдалося увійти. Спробуйте ще раз.'}
        </p>
      )}
      <p className="mb-4">{message}</p>
      <a href="/auth/telegram/start" className="grid min-h-12 place-items-center rounded-xl bg-ink px-4 font-semibold text-on-ink">
        Увійти через Telegram
      </a>
    </Page>
  );
}
