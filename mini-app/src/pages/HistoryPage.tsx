import { useCallback, useState } from 'react';
import { api, read } from '../api/client';
import { Button, Empty, Loaded, Page, Row, Sheet } from '../components/ui';
import { useResource } from '../hooks/useResource';
import { formatDate, formatLabs } from '../utils/format';

export function HistoryPage() {
  const [page, setPage] = useState(1);
  const load = useCallback(() => read(api.GET('/api/queue-entries', { params: { query: { page } } })), [page]);
  const history = useResource(`history:${page}`, load);
  return (
    <Page title="Історія здач" back="profile">
      <Loaded resource={history}>
        {({ items, more }) => (
          <>
            {items.length ? (
              <Sheet>
                {items.map((item) => (
                  <Row
                    key={item.id}
                    title={item.subject}
                    note={`${formatDate(item.finishedAt ?? item.joinedAt)}, ${formatLabs(item.labs)}`}
                    end={<span className={`text-sm font-semibold ${item.status === 'completed' ? 'text-done' : 'text-muted'}`}>{item.statusLabel}</span>}
                  />
                ))}
              </Sheet>
            ) : (
              <Empty>Тут з’являться завершені записи.</Empty>
            )}
            <div className="mt-4 grid grid-cols-2 gap-2">
              <Button tone="plain" disabled={page === 1} onClick={() => setPage(page - 1)}>
                Новіші
              </Button>
              <Button tone="plain" disabled={!more} onClick={() => setPage(page + 1)}>
                Давніші
              </Button>
            </div>
          </>
        )}
      </Loaded>
    </Page>
  );
}
