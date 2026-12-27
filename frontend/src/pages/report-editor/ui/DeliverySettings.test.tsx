import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it, vi } from 'vitest';
import { pages } from '../../../shared/api';
import { MemoryRouter } from 'react-router';
import { DeliverySettings } from './DeliverySettings';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));
vi.mock('../../../entities/session', () => ({
  useSessionState: () => ({ version: 1, state: {} }),
}));

it('читает до total и отказывает при обрыве пагинации', async () => {
  const page = vi.fn(async ({ offset }: { offset: number }) => ({
    data: { items: [offset], total: 2 },
  }));
  expect(await pages(page)).toEqual([0, 1]);
  expect(page).toHaveBeenLastCalledWith({ limit: 200, offset: 1 });
  page.mockResolvedValueOnce({ data: { items: [], total: 2 } });
  await expect(pages(page)).rejects.toThrow('страниц');
});

it('сохраняет исчезнувшее имя и разрешает снять конфликтующее расписание', () => {
  const client = new QueryClient();
  const render = (blocked: boolean) =>
    renderToStaticMarkup(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <DeliverySettings
            recipients={['old']}
            crons={['daily']}
            blocked={blocked}
            onChange={vi.fn()}
          />
        </MemoryRouter>
      </QueryClientProvider>,
    );
  expect(render(true)).toContain('Загрузка');
  const id = '00000000-0000-4000-8000-000000000002';
  const actions = { view: true, use: true };
  client.setQueryData(['recipients', 1], [{ id, actions, name: 'old', type: 'tg' }]);
  expect(render(true)).toContain('/recipients/' + id);
  client.setQueryData(['recipients', 1], []);
  expect(render(true)).not.toContain('/recipients/' + id);
  client.setQueryData(
    ['crons', 1],
    [
      { id, actions, name: 'daily', enabled: true },
      { actions, name: 'weekly', enabled: false },
    ],
  );
  const conflict = render(true);
  expect(conflict).toContain('/crons/' + id);
  expect(conflict).toContain('old');
  expect(conflict).toContain('нет в списке');
  expect(conflict).toContain('Конфликт');
  expect(conflict).toContain('выключено');
  expect(conflict).not.toContain('удаление сообщений');
  expect(conflict.match(/<input[^>]*disabled[^>]*>/g)).toHaveLength(1);
  expect(conflict.match(/<input[^>]*checked[^>]*>/g)).toHaveLength(2);
  expect(render(false)).not.toMatch(/<input[^>]*disabled/);
});
