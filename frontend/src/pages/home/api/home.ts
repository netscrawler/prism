import { getHome, readError, type HomeItem } from '../../../shared/api';
import { linkTo } from '../../../shared/routes';

function tile(item: HomeItem) {
  const { report_id: id, node_id: node, title, pinned, report_title } = item;
  if (
    typeof id !== 'string' ||
    typeof title !== 'string' ||
    typeof pinned !== 'boolean' ||
    (node !== undefined && (typeof node !== 'string' || typeof report_title !== 'string'))
  )
    throw new Error('Не удалось прочитать ссылку.');
  const href =
    node === undefined
      ? linkTo('/reports/:id', { id })
      : linkTo('/reports/:id/dashboards/:node', { id, node });
  return { ...item, href };
}

export async function readHome(signal: AbortSignal) {
  const { data, response, error } = await getHome({ signal });
  if (!response?.ok) throw readError({ error, response });
  try {
    if (data && Array.isArray(data.pinned) && Array.isArray(data.recent))
      return { pinned: data.pinned.map(tile), recent: data.recent.map(tile) };
  } catch {
    // Невалидный маршрут не должен стать ссылкой.
  }
  throw new Error('Не удалось прочитать главную страницу.');
}
