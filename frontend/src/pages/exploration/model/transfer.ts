import type {
  DatasetDraft,
  ExecuteExplorationData,
  ExecuteExplorationSqlData,
} from '../../../shared/api';
import { sensitive } from './library';
import type { FileRequest } from './session';
import { quote, splitSQL, tokens } from './sql';

export type TransferRequest =
  | ExecuteExplorationData['body']
  | (ExecuteExplorationSqlData['body'] & { previous?: boolean; aliases?: string[] })
  | FileRequest;

type Node = DatasetDraft['definition']['nodes'][number] & { output: string };

const temporary =
  'Для переноса нужен постоянный источник. В шагах DuckDB используйте только таблицу input.';
const secret = 'Уберите чувствительные параметры и реквизиты из запроса перед переносом.';

function checkText(text: string) {
  if (sensitive.test(text) || /:\/\/[^/\s]+@|\bbearer\s+\S/i.test(text)) throw new Error(secret);
}

function duckQuery(sql: string, previous: string, params: Record<string, string>) {
  let query = '',
    end = 0,
    depth = 0;
  const from = new Set<number>();
  const words = [...tokens(sql)].filter((token) => !token.comment);
  for (const [i, { value, start, end: next }] of words.entries()) {
    if (value === '(') depth++;
    if (value === ')') from.delete(depth--);
    if (/^(where|group|order|having|limit|qualify|union|select)$/i.test(value)) from.delete(depth);
    if (
      /^(from|join|table|pivot|unpivot|summarize)$/i.test(value) ||
      (value === ',' && from.has(depth))
    ) {
      from.add(depth);
      const table = words[i + 1]?.value;
      const nextWord = words[i + 2]?.value ?? '';
      if (
        table === '('
          ? !/^(select|with|from|values)$/i.test(nextWord)
          : !/^(input|"input")$/i.test(table ?? '') || nextWord === '.'
      )
        throw new Error(temporary);
    }
    if (/^\$[a-zA-Z_]\w*$/.test(value)) {
      const name = value.slice(1);
      if (!Object.hasOwn(params, name)) throw new Error('Укажите параметры шага.');
      query += sql.slice(end, start) + '(SELECT ' + params[name] + ' FROM _params)';
      end = next;
    }
  }
  return `WITH input AS (SELECT * FROM ${previous})\nSELECT * FROM (\n${query + sql.slice(end)}\n) AS output`;
}

export function transferGraph(requests: TransferRequest[], target?: 'dashboard') {
  if (!requests.length) throw new Error(temporary);
  const nodes: Node[] = [];
  const parameters: { name: string; type: 'string'; default: string }[] = [];
  for (const request of requests) {
    const { kind } = request;
    const id = 'step' + (nodes.length + 1);
    const previous = nodes.at(-1);
    if (
      kind === 'file' ||
      kind === 'run' ||
      kind === 'dashboard' ||
      (kind !== 'duckdb' && previous)
    )
      throw new Error(temporary);

    if (kind === 'dataset') {
      const { dataset_id, version, table, dataset_params: constants } = request;
      for (const [key, value] of Object.entries(constants ?? {})) {
        checkText(key);
        if (typeof value === 'string') checkText(value);
        else if (
          typeof value !== 'boolean' &&
          typeof value !== 'number' &&
          !('isRawJSON' in JSON && typeof JSON.isRawJSON === 'function' && JSON.isRawJSON(value))
        )
          throw new Error('Проверьте параметры набора.');
      }
      nodes.push({
        id,
        output: id,
        component: 'src.dataset',
        properties: { dataset_id, version, table, constants },
      });
      continue;
    }

    const params = Object.fromEntries(
      Object.entries('params' in request ? (request.params ?? {}) : {}).map(([key, value]) => {
        checkText(key);
        checkText(value);
        if (target === 'dashboard') {
          // У дашборда нет _params, а строки с = исполняются как CEL.
          if (kind === 'duckdb' || value.startsWith('='))
            throw new Error(
              'Для дашборда уберите параметры DuckDB и значения, начинающиеся с «=».',
            );
          return [key, value];
        }
        const name = 'p' + (parameters.length + 1);
        parameters.push({ name, type: 'string', default: value });
        return [key, kind === 'duckdb' ? name : '=params.' + name];
      }),
    );
    let properties: Record<string, unknown>;
    if ('sql' in request) {
      checkText(request.sql);
      const statements = splitSQL(request.sql, request.kind);
      if (
        statements.length !== 1 ||
        statements[0]!.names.some((name) => !Object.hasOwn(params, name))
      )
        throw new Error('Проверьте запрос и его параметры.');
      const sql = statements[0]!.sql;
      const aliases = request.aliases ? '(' + request.aliases.map(quote).join(', ') + ')' : '';
      if (kind === 'duckdb') {
        if (!previous || !request.previous) throw new Error(temporary);
        nodes.push({
          id,
          output: id,
          component: 'xf.sql',
          inputs: [previous.id],
          properties: { sql: duckQuery(sql, previous.output, params) + aliases },
        });
        continue;
      }
      // pgx распознаёт @имя даже внутри строк PostgreSQL в dollar quotes.
      for (const { value } of tokens(sql))
        if (value.startsWith('$') && /@[a-z_]/i.test(value))
          throw new Error('Для строк с @ используйте одинарные кавычки.');
      if (request.aliases?.some((name) => new TextEncoder().encode(name).length > 63))
        throw new Error('Задайте уникальные имена колонок до 63 байт.');
      properties = {
        query: aliases ? 'SELECT * FROM (\n' + sql + '\n) AS source' + aliases : sql,
        params,
      };
    } else if (kind === 'postgres') {
      properties = { query: 'SELECT * FROM ' + quote(request.schema) + '.' + quote(request.table) };
    } else {
      checkText(request.table);
      if (kind === 'jira' || kind === 'metabase' || kind === 'appmetrica') {
        properties = {
          card_uuid:
            kind === 'appmetrica'
              ? 'https://api.appmetrica.yandex.net/stat/v1/data'
              : request.table,
          params,
        };
      } else properties = { query: request.table, params };
    }
    if (!request.connection) throw new Error('Укажите подключение.');
    checkText(request.connection);
    nodes.push({
      id,
      output: id,
      component: kind === 'grafana' ? 'src.grafana_alerts' : 'src.' + kind,
      connection: request.connection,
      properties,
    });
  }
  return { nodes, parameters };
}
