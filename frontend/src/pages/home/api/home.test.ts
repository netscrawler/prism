import { expect, it, vi } from 'vitest';
import { readHome } from './home';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

const report = { report_id: '00000000-0000-4000-8000-000000000001', title: 'План', pinned: true };
const dashboard = { ...report, node_id: 'summary', report_title: 'План' };
const signal = new AbortController().signal;

it('ведёт на конкретный выход и отчёт без загрузки данных отчёта', async () => {
  const request = vi.fn(async () =>
    Response.json({
      pinned: [dashboard],
      recent: [report, dashboard],
    }),
  );
  vi.stubGlobal('fetch', request);
  const { pinned, recent } = await readHome(signal);
  const path = '/reports/' + report.report_id;
  expect(pinned[0]?.href).toBe(path + '/dashboards/summary');
  expect(recent.map((item) => item.href)).toEqual([path, pinned[0]?.href]);
  expect(request).toHaveBeenCalledTimes(1);
});

it.each([{ report_id: '../login' }, { node_id: '../edit' }, { node_id: null }, { pinned: 0 }])(
  'не показывает недостоверные ссылки %j',
  async (bad) => {
    vi.stubGlobal('fetch', async () =>
      Response.json({ pinned: [report], recent: [{ ...dashboard, ...bad }] }),
    );
    await expect(readHome(signal)).rejects.toThrow('Не удалось прочитать главную страницу.');
  },
);
