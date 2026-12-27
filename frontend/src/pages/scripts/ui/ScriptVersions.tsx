import { useQuery } from '@tanstack/react-query';
import { useLayoutEffect, useRef, useState } from 'react';
import { useSessionState } from '../../../entities/session';
import {
  listScriptVersions,
  getScriptVersion,
  diffScriptVersions,
  pageParams,
  readError,
  type ScriptVersion,
  type ScriptDetail,
  type ScriptVersionMetadata,
} from '../../../shared/api';
import { Confirm } from '../../../shared/ui/Confirm';
import { Code } from '../../../shared/ui/code-editor/Code';
import styles from '../../../shared/ui/Resource.module.css';
import history from './ScriptVersions.module.css';

type Props = {
  script: ScriptDetail;
  blocked: boolean;
  onUnavailable: (value: boolean) => void;
  onRollback?: (target: ScriptVersion) => void;
};

export function ScriptVersions({ script, blocked, onRollback, onUnavailable }: Props) {
  const { version, state } = useSessionState();
  const [offset, setOffset] = useState(0);
  const [selected, setSelected] = useState<number>();
  const preview = useRef<HTMLDivElement>(null);
  const [from, setFrom] = useState<number>();
  const [to, setTo] = useState<number>();
  const [confirm, setConfirm] = useState(false);
  const { limit } = pageParams();
  const path = { id: script.id };
  const key = ['script-versions', version, script.id];
  const active = state.status === 'authenticated';
  const options = { retry: false, gcTime: 0, staleTime: Infinity };
  const list = useQuery({
    ...options,
    queryKey: [...key, 'list', script.revision, offset],
    enabled: active,
    queryFn: async ({ signal }) => {
      const result = await listScriptVersions({ path, signal, query: { limit, offset } });
      if (!result.data) throw readError(result);
      const items: ScriptVersionMetadata[] = result.data.items;
      return { items, total: result.data.total };
    },
  });
  const canCompare = (list.data?.total ?? 0) > 1;
  const detail = useQuery({
    ...options,
    queryKey: [...key, 'detail', selected],
    enabled: active && !!selected,
    queryFn: async ({ signal }) => {
      const result = await getScriptVersion({ path: { ...path, version: selected! }, signal });
      if (!result.data) throw readError(result);
      return result.data;
    },
  });
  const diff = useQuery({
    ...options,
    queryKey: [...key, 'diff', from, to],
    enabled: active && !!from && !!to && from !== to,
    queryFn: async ({ signal }) => {
      const result = await diffScriptVersions({ path, query: { from: from!, to: to! }, signal });
      if (!result.data) throw readError(result);
      return result.data.changes.find((change) => change.path === '/code') ?? null;
    },
  });
  const item = detail.data;
  useLayoutEffect(() => {
    if (item) preview.current?.focus();
  }, [item]);
  const queries = [list, detail, diff];
  const denied = queries.some(
    ({ error }) => error && 'status' in error && (error.status === 404 || error.status === 403),
  );
  useLayoutEffect(() => {
    if (denied) onUnavailable(true);
  }, [denied, onUnavailable]);
  return (
    <section aria-label="История версий">
      {queries.some((query) => query.isFetching) && <p role="status">Загружаем версии…</p>}
      {queries.map(
        ({ error, refetch }, i) =>
          error && (
            <div role="alert" key={i}>
              {error.message}
              <button onClick={() => void refetch()}>Повторить загрузку</button>
            </div>
          ),
      )}
      {list.data && (
        <>
          {list.data.items.length ? (
            <table className={history.versions}>
              <thead>
                <tr>
                  <th>Версия</th>
                  <th>Автор и время</th>
                  <th>Комментарий</th>
                  {canCompare && (
                    <>
                      <th>Из</th>
                      <th>В</th>
                    </>
                  )}
                </tr>
              </thead>
              <tbody>
                {list.data.items.map((row) => (
                  <tr key={row.version}>
                    <td>
                      <button
                        aria-label={'Открыть версию ' + row.version}
                        aria-pressed={selected === row.version}
                        onClick={() => setSelected(row.version)}
                      >
                        {row.version}
                      </button>
                    </td>
                    <td>
                      {row.author.login} ·{' '}
                      <time dateTime={row.created_at}>
                        {new Date(row.created_at).toLocaleString('ru-RU', {
                          dateStyle: 'short',
                          timeStyle: 'long',
                        })}
                      </time>
                    </td>
                    <td>
                      {row.rollback_from && (
                        <a
                          href={'#script-version-' + row.rollback_from}
                          onClick={(event) => {
                            event.preventDefault();
                            if (selected === row.rollback_from) preview.current?.focus();
                            else setSelected(row.rollback_from!);
                          }}
                        >
                          Откат к версии {row.rollback_from}
                        </a>
                      )}
                      {row.comment || (!row.rollback_from && '—')}
                    </td>
                    {canCompare && (
                      <>
                        <td>
                          <label>
                            <input
                              type="radio"
                              name="from"
                              aria-label={'Из версии ' + row.version}
                              checked={from === row.version}
                              disabled={to === row.version}
                              onChange={() => setFrom(row.version)}
                            />
                          </label>
                        </td>
                        <td>
                          <label>
                            <input
                              type="radio"
                              name="to"
                              aria-label={'В версию ' + row.version}
                              checked={to === row.version}
                              disabled={from === row.version}
                              onChange={() => setTo(row.version)}
                            />
                          </label>
                        </td>
                      </>
                    )}
                  </tr>
                ))}
              </tbody>
            </table>
          ) : (
            <p>История пуста.</p>
          )}
          {list.data.total > limit && (
            <div className={styles.row}>
              <button disabled={!offset} onClick={() => setOffset(offset - limit)}>
                Назад
              </button>
              {offset + 1}–{offset + list.data.items.length} из {list.data.total}
              <button
                disabled={offset + limit >= list.data.total}
                onClick={() => setOffset(offset + limit)}
              >
                Далее
              </button>
            </div>
          )}
        </>
      )}
      {(from || to) && (
        <h3>
          Сравнение версий {from ?? '…'} → {to ?? '…'}
        </h3>
      )}
      {from && to && (
        <button
          onClick={() => {
            setFrom(to);
            setTo(from);
          }}
        >
          Поменять местами
        </button>
      )}
      {diff.data === null && <p>Код не изменился.</p>}
      {diff.data && (
        <dl className={styles.values}>
          <dt>Было · Версия {from}</dt>
          <dd>
            <code>{String(diff.data.old_value)}</code>
          </dd>
          <dt>Стало · Версия {to}</dt>
          <dd>
            <code>{String(diff.data.new_value)}</code>
          </dd>
        </dl>
      )}
      {item && (
        <div id={'script-version-' + item.version} tabIndex={-1} ref={preview}>
          <Code
            language="lua"
            label={'Код версии ' + item.version}
            value={item.code}
            readOnly
            required={false}
            hints={[]}
            onChange={() => {}}
          />
          {onRollback && (
            <button disabled={blocked} onClick={() => setConfirm(true)}>
              Откатить
            </button>
          )}
          {confirm && onRollback && (
            <Confirm
              title={'Откатить «' + script.name + '» к версии ' + item.version + '?'}
              action={'Откатить к версии ' + item.version}
              onCancel={() => setConfirm(false)}
              onConfirm={() => {
                setConfirm(false);
                onRollback(item);
              }}
            >
              Код сохранится новой версией. Следующие запуски связанных отчётов будут использовать
              этот код.
            </Confirm>
          )}
        </div>
      )}
    </section>
  );
}
