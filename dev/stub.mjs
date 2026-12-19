import { createServer } from 'node:http';
import { setTimeout as sleep } from 'node:timers/promises';

const data = new Map([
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
]);

createServer(async (req, res) => {
  req.resume();
  const path = req.url.split('?')[0];
  let result = data.get(path);
  if (path.endsWith('/getMe')) {
    result = { ok: true, result: { id: 1234567890, is_bot: true, first_name: 'Prism', username: 'prism_dev_bot' } };
  } else if (path.endsWith('/getUpdates')) {
    await sleep(2000);
    result = { ok: true, result: [] };
  }
  res.writeHead(result ? 200 : 404, { 'Content-Type': 'application/json' });
  res.end(JSON.stringify(result ?? { ok: false, error_code: 404, description: 'Unknown endpoint' }));
}).listen(8081, '0.0.0.0');
