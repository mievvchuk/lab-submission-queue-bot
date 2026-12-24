import { navigate } from '../hooks/router';
import { haptic } from '../utils/telegram';

const tabs = [
  { path: '', label: 'Головна', icon: 'M4 11 12 4l8 7v8a1 1 0 0 1-1 1h-4v-6H9v6H5a1 1 0 0 1-1-1z' },
  { path: 'queues', label: 'Черга', icon: 'M9 6h11M9 12h11M9 18h11M4 6h.01M4 12h.01M4 18h.01' },
  { path: 'journal', label: 'Журнал', icon: 'M6 4h12a1 1 0 0 1 1 1v14a1 1 0 0 1-1 1H6a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1zM9 4v16M12.5 9H16M12.5 13H16' },
  { path: 'profile', label: 'Профіль', icon: 'M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM4.5 20a7.5 7.5 0 0 1 15 0' },
];

export function TabBar({ current }: { current: string }) {
  return (
    <nav data-tour="tabs" aria-label="Розділи" className="fixed inset-x-0 bottom-0 z-10 border-t border-line bg-sheet pb-[env(safe-area-inset-bottom)]">
      <ul className="mx-auto grid max-w-xl grid-cols-4">
        {tabs.map((tab) => {
          const active = tab.path === current;
          return (
            <li key={tab.path}>
              <button
                type="button"
                aria-current={active ? 'page' : undefined}
                onClick={() => {
                  haptic('select');
                  navigate(tab.path);
                }}
                className={`relative flex min-h-16 w-full flex-col items-center justify-center gap-0.5 text-xs font-semibold ${active ? 'text-ink' : 'text-muted'}`}
              >
                {active && <span className="absolute top-0 h-1 w-10 rounded-b-full bg-ink" />}
                <svg viewBox="0 0 24 24" className="size-6 fill-none stroke-current stroke-2" aria-hidden="true">
                  <path d={tab.icon} strokeLinecap="round" strokeLinejoin="round" />
                </svg>
                {tab.label}
              </button>
            </li>
          );
        })}
      </ul>
    </nav>
  );
}
