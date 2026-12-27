import { createServer } from 'node:http';
import { setTimeout as sleep } from 'node:timers/promises';

const data = new Map([
  ['/', { ok: true }],
  ['/health', { ok: true }],
  ['/sales', [
    { region: 'Москва', orders: 18, revenue: 91200 },
    { region: 'Казань', orders: 12, revenue: 57600 },
    { region: 'Пермь', orders: 9, revenue: 42300 },
  ]],
  ['/tickets', [
    { team: 'Поддержка', open: 7, resolved: 38 },
    { team: 'Разработка', open: 4, resolved: 16 },
  ]],
  ['/orders', [
    { day: 'Пн', paid: 214, sent: 180 },
    { day: 'Вт', paid: 246, sent: 222 },
    { day: 'Ср', paid: 220, sent: 218 },
    { day: 'Чт', paid: 312, sent: 244 },
    { day: 'Пт', paid: 386, sent: 350 },
    { day: 'Сб', paid: 272, sent: 298 },
    { day: 'Вс', paid: 195, sent: 188 },
  ]],
  ['/traffic', [
    { channel: 'Поиск', visits: 8300, leads: 332 },
    { channel: 'Реклама', visits: 5600, leads: 196 },
    { channel: 'Рассылки', visits: 3250, leads: 260 },
    { channel: 'Соцсети', visits: 2400, leads: 72 },
    { channel: 'Партнёры', visits: 1200, leads: 96 },
  ]],
  ['/stock', [
    { warehouse: 'Казань', item: 'Клавиатура', qty: 123, reserved: 44 },
    { warehouse: 'Казань', item: 'Монитор', qty: 52, reserved: 18 },
    { warehouse: 'Казань', item: 'Гарнитура', qty: 36, reserved: 32 },
    { warehouse: 'Пермь', item: 'Клавиатура', qty: 72, reserved: 12 },
    { warehouse: 'Пермь', item: 'Монитор', qty: 24, reserved: 24 },
    { warehouse: 'Пермь', item: 'Гарнитура', qty: 95, reserved: 27 },
  ]],
  ['/budget', [
    { category: 'Облако', planned: 340000, spent: 306000 },
    { category: 'Лицензии', planned: 250000, spent: 256800 },
    { category: 'Оборудование', planned: 190000, spent: 178500 },
    { category: 'Обучение', planned: 110000, spent: 86700 },
    { category: 'Связь', planned: 68000, spent: 62500 },
  ]],
  ['/funnel', [
    { stage: 'Визит', users: 9120 },
    { stage: 'Просмотр товара', users: 6830 },
    { stage: 'Корзина', users: 3120 },
    { stage: 'Оформление', users: 1950 },
    { stage: 'Оплата', users: 1350 },
  ]],
  ['/shift', [{ resolved: 12, ongoing: 1 }]],
]);

createServer(async (req, res) => {
  req.resume();
  const path = req.url.split('?')[0];
  let result = data.get(path);
  if (path.endsWith('/getMe')) {
    result = { ok: true, result: { id: 1234567890, is_bot: true, first_name: 'Prism', username: 'Prism_dev_bot' } };
  } else if (path === '/me') {
    result = { user_id: 123456789, is_bot: true, first_name: 'Prism', username: 'Prism_max_bot' };
  } else if (path === '/updates') {
    await sleep(2000);
    result = { updates: [], marker: 0 };
  } else if (path.endsWith('/getUpdates')) {
    await sleep(2000);
    result = { ok: true, result: [] };
  }
  res.writeHead(result ? 200 : 404, { 'Content-Type': 'application/json' });
  res.end(JSON.stringify(result ?? { ok: false, error_code: 404, description: 'Unknown endpoint' }));
}).listen(8081, '0.0.0.0');
