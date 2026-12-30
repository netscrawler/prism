import { Menu } from '@mantine/core';
import { useDebouncedValue, useHotkeys, useMediaQuery } from '@mantine/hooks';
import { useQuery } from '@tanstack/react-query';
import {
  Archive,
  Plus,
  Pencil,
  FileJson,
  CircleAlert,
  CircleCheck,
  CirclePause,
  ListFilter,
  Files,
  Info,
  LoaderCircle,
  RefreshCw,
  Search,
  X,
} from 'lucide-react';
import { useLayoutEffect, useState } from 'react';
import { Link, useLocation } from 'react-router';
import { RunStatus } from '../../../entities/run';
import { readCatalog, reportMenu } from '../../../entities/report';
import {
  can,
  useBeforeSessionCheck,
  useListReturn,
  useSession,
  useSessionState,
} from '../../../entities/session';
import { pageParams, type ReportListFull, type ReportListViewer } from '../../../shared/api';
import { editorLink, linkTo, routePattern } from '../../../shared/routes';
import { SavedRun } from '../../../widgets/saved-run';
import { GroupFilter } from './GroupFilter';
import { Lifecycle, type Selection } from './Lifecycle';
import { searchShortcut } from './searchShortcut';
import styles from './Catalog.module.css';

const initial = { q: '', groups: [] as string[], groupSearch: '', active: '' };
function hasCommands(row: ReportListFull | ReportListViewer): row is ReportListFull {
  return (
    'archived' in row && (row.actions.edit || (!row.archived && row.active && row.actions.use))
  );
}

export function Catalog({
  archived,
  copyDraft,
}: {
  archived: boolean;
  copyDraft: React.RefObject<{ owner: string; id: string; name: string; comment: string } | null>;
}) {
  const me = useSession();
  const { key, state: origin } = useLocation();
  const reportState = { fromCatalog: { key, archived } };
  const full = can(me, 'edit_reports');
  const [selection, select] = useState<Selection | { row: ReportListFull; action: 'manual' }>();
  const [notice, setNotice] = useState<{ message: string; copyId?: string }>();
  const { version, state, clearFailure } = useSessionState();
  const { saved, remember, restore } = useListReturn<
    typeof initial & { expanded?: boolean; details?: string[] }
  >(version, false, origin?.catalogKey);
  const { expanded: savedExpanded, details: savedDetails, ...savedFilters } = saved?.filters ?? {};
  const [filters, setFilters] = useState({ ...initial, ...savedFilters });
  const [page, setPage] = useState(saved?.page ?? 1);
  const compact = useMediaQuery('(max-width: 960px)');
  const [expanded, setExpanded] = useState(
    savedExpanded ?? !!(filters.active || filters.groups.length || filters.groupSearch),
  );
  const [opened, setOpened] = useState(savedDetails ?? []);
  function rememberRow(id: string) {
    remember(id, { ...filters, expanded, details: opened }, page);
  }
  useBeforeSessionCheck(() => rememberRow(document.activeElement?.id || 'report-search'));
  const detailLabel = full ? 'Последний запуск' : 'Период';
  useHotkeys([searchShortcut]);
  const [search] = useDebouncedValue(filters.q, 300);
  const failure = state.failure?.path;
  const denied = failure === '/api/v1/reports' || (full && failure === '/api/v1/groups');
  const { limit } = pageParams();
  const offset = (page - 1) * limit;
  const query = {
    q: filters.q || undefined,
    group_id: filters.groups.length ? filters.groups : undefined,
    active: filters.active ? filters.active === 'true' : undefined,
    archived,
    offset,
  };
  const ready = !denied && search === filters.q;
  const result = useQuery({
    queryKey: ['report-catalog', version, query],
    queryFn: ({ signal }) => readCatalog(query, full, signal),
    enabled: ready,
    gcTime: 0,
    retry: false,
  });
  const { error } = result;
  const data =
    ready && !error && !result.isFetching && result.isFetchedAfterMount ? result.data : undefined;
  const collapsed = compact && !expanded;
  const activeLabel = filters.active === 'true' ? 'Активные' : 'Выключенные';
  const filterCount = filters.groups.length + Number(!!filters.active) + Number(!!filters.q);
  useLayoutEffect(() => {
    if (!data) return;
    const last = pageParams({ offset }, data.total).offset;
    if (offset > last) {
      document.getElementById('report-search')?.focus();
      change(filters, last / limit + 1);
      return;
    }
    restore('report-search');
  }, [data, filters, limit, offset, restore]);

  function change(next: typeof initial, nextPage = 1) {
    remember(document.activeElement?.id || 'report-search', next, nextPage);
    setOpened([]);
    setFilters(next);
    setPage(nextPage);
  }

  function changeSelection(next: typeof initial) {
    if (collapsed) document.getElementById('report-filters')?.focus();
    change(next);
  }

  function closeDialog(message?: string, copyId?: string) {
    copyDraft.current = null;
    select(undefined);
    if (message) {
      setNotice({ message, copyId });
      document.getElementById('report-search')?.focus();
      void result.refetch();
    }
  }

  const showCommands = data?.items.some(hasCommands);
  const rows = data?.items.map((row) => {
    const Icon = row.active ? CircleCheck : CirclePause;
    const status = (
      <span className={styles.status} style={{ color: row.active ? 'var(--good)' : 'var(--bad)' }}>
        <Icon size={14} aria-hidden /> {row.active ? 'Активен' : 'Выключен'}
        {archived && ' · В архиве'}
      </span>
    );
    const detail =
      'uses_period' in row ? (
        row.uses_period ? (
          'Используется'
        ) : (
          'Без периода'
        )
      ) : row.last_run_status ? (
        <RunStatus state={row.last_run_status} />
      ) : (
        '—'
      );
    const link = (
      <Link
        id={'report-' + row.id}
        to={linkTo('/reports/:id', { id: row.id })}
        state={reportState}
        onClick={(event) => rememberRow(event.currentTarget.id)}
      >
        {row.title} <code>{row.name}</code>
      </Link>
    );
    const editLabel = (archived ? 'Открыть JSON ' : 'Редактировать ') + row.name;
    const EditIcon = archived ? FileJson : Pencil;
    const actions = hasCommands(row) && (
      <div className={styles.actions}>
        {row.actions.edit && (
          <Link
            to={editorLink(row.id, archived ? 'json' : undefined)}
            state={reportState}
            id={'edit-' + row.id}
            aria-label={editLabel}
            title={editLabel}
            onClick={(event) => rememberRow(event.currentTarget.id)}
          >
            <EditIcon size={15} aria-hidden />
          </Link>
        )}
        <Menu {...reportMenu}>
          <Menu.Target>
            <button className={styles.trigger} aria-label="Действия" title="Действия">
              <Info size={15} aria-hidden />
            </button>
          </Menu.Target>
          <Menu.Dropdown
            onClick={({ currentTarget }) => {
              // Диалог вернёт фокус на кнопку строки после размонтирования меню.
              const trigger = currentTarget.getAttribute('aria-labelledby');
              if (trigger) document.getElementById(trigger)?.focus({ preventScroll: true });
            }}
          >
            {!row.archived && row.active && row.actions.use && (
              <Menu.Item
                onClick={() => {
                  rememberRow('report-' + row.id);
                  select({ row, action: 'manual' });
                }}
              >
                Запустить с рассылкой
              </Menu.Item>
            )}
            {row.actions.edit && (
              <Menu.Item
                onClick={() => {
                  rememberRow('report-' + row.id);
                  setNotice(undefined);
                  select({ row, action: 'Копировать' });
                }}
              >
                Копировать
              </Menu.Item>
            )}
            {!row.archived && row.actions.edit && (
              <Menu.Item onClick={() => select({ row, action: 'Архивировать' })}>
                Архивировать
              </Menu.Item>
            )}
            {row.archived && row.actions.manage && can(me, 'restore_reports') && (
              <Menu.Item onClick={() => select({ row, action: 'Восстановить' })}>
                Восстановить
              </Menu.Item>
            )}
            {row.archived && row.actions.manage && can(me, 'delete_reports') && (
              <Menu.Item onClick={() => select({ row, action: 'Удалить навсегда' })}>
                Удалить навсегда
              </Menu.Item>
            )}
          </Menu.Dropdown>
        </Menu>
      </div>
    );
    if (compact)
      return (
        <li key={row.id}>
          <div className={styles.heading}>
            {link}
            {status}
          </div>
          {actions}
          <details
            open={opened.includes(row.id)}
            onToggle={(e) => {
              const open = e.currentTarget.open;
              setOpened((ids) => {
                if (open === ids.includes(row.id)) return ids;
                return open ? [...ids, row.id] : ids.filter((id) => id !== row.id);
              });
            }}
          >
            <summary>Подробности</summary>
            <dl>
              <dt>{detailLabel}</dt>
              <dd>{detail}</dd>
            </dl>
          </details>
        </li>
      );
    return (
      <tr key={row.id}>
        <td>{link}</td>
        <td>{status}</td>
        <td>{detail}</td>
        {showCommands && <td>{actions}</td>}
      </tr>
    );
  });

  return (
    <section className={styles.catalog}>
      <header>
        <h2>{archived ? 'Архив отчётов' : 'Отчёты'}</h2>
        {full && !archived && (
          <Link
            to="/reports/new"
            id="create-report"
            state={reportState}
            onClick={(event) => rememberRow(event.currentTarget.id)}
          >
            <Plus size={15} aria-hidden />
            Создать отчёт
          </Link>
        )}
        {full && (
          <Link
            to={archived ? '/reports' : '/reports?archived=true'}
            onClick={(event) => rememberRow(event.currentTarget.id)}
            id="archive-toggle"
          >
            {archived ? <Files size={15} aria-hidden /> : <Archive size={15} aria-hidden />}
            {archived ? 'К отчётам' : 'Архив'}
          </Link>
        )}
      </header>
      {notice && (
        <p role="status">
          {notice.message}
          {typeof notice.copyId === 'string' &&
            routePattern('/reports/' + notice.copyId) === '/reports/:id' && (
              <Link to={linkTo('/reports/:id', { id: notice.copyId })} state={reportState}>
                Открыть копию
              </Link>
            )}
        </p>
      )}
      {selection?.action === 'manual' && (
        <SavedRun mode="manual" id={selection.row.id} onCancel={closeDialog} />
      )}
      {selection && selection.action !== 'manual' && (
        <Lifecycle
          selection={selection}
          initial={
            copyDraft.current?.owner === me.id && copyDraft.current.id === selection.row.id
              ? copyDraft.current
              : undefined
          }
          rememberCopy={(name, comment) => {
            copyDraft.current = { owner: me.id, id: selection.row.id, name, comment };
          }}
          close={closeDialog}
        />
      )}
      <div className={styles.filters}>
        <label>
          <span>
            {archived ? 'Поиск в архиве отчётов' : 'Поиск по отчётам'}{' '}
            <kbd aria-hidden>{searchShortcut[0]}</kbd>
          </span>
          <span className={styles.search}>
            <Search aria-hidden size={15} />
            <input
              id="report-search"
              aria-keyshortcuts={searchShortcut[0]}
              type="search"
              placeholder="Заголовок или имя"
              value={filters.q}
              onChange={(event) =>
                change({ ...filters, q: Array.from(event.target.value).slice(0, 200).join('') })
              }
            />
          </span>
        </label>
        {compact && (
          <button
            id="report-filters"
            aria-expanded={expanded}
            onClick={() => setExpanded(!expanded)}
          >
            <ListFilter aria-hidden size={15} />
            Фильтры{data && filterCount > 0 && ` (${filterCount})`}
          </button>
        )}
        {full && !collapsed && (
          <label>
            Активность
            <select
              id="report-active"
              value={filters.active}
              onChange={(event) => change({ ...filters, active: event.target.value })}
            >
              <option value="">Все</option>
              <option value="true">Активные</option>
              <option value="false">Выключенные</option>
            </select>
          </label>
        )}
        {full && collapsed && filters.active && !denied && (
          <button
            aria-label={'Убрать ' + activeLabel}
            onClick={() => changeSelection({ ...filters, active: '' })}
          >
            {activeLabel} <X size={13} aria-hidden />
          </button>
        )}
        {!denied && (
          <GroupFilter
            collapsed={collapsed}
            selected={filters.groups}
            search={filters.groupSearch}
            onSearch={(groupSearch) => change({ ...filters, groupSearch }, page)}
            onChange={(groups) => changeSelection({ ...filters, groups, groupSearch: '' })}
          />
        )}
        <button onClick={() => change(initial)}>Сбросить</button>
        <button
          aria-label="Обновить список"
          title="Обновить список"
          disabled={!ready || result.isFetching}
          onClick={() => void result.refetch()}
        >
          <RefreshCw size={15} aria-hidden />
        </button>
      </div>
      {denied ? (
        <button onClick={() => clearFailure(failure)}>Повторить</button>
      ) : (
        ready &&
        error && (
          <>
            <p role="alert">
              <CircleAlert size={15} aria-hidden /> {error.message}
            </p>
            <button onClick={() => void result.refetch()}>Повторить</button>
          </>
        )
      )}
      {ready && result.isFetching && (
        <p role="status">
          <LoaderCircle aria-hidden size={15} /> {data ? 'Обновляем список…' : 'Загружаем отчёты…'}
        </p>
      )}
      {data && (
        <>
          <div className={styles.pages}>
            <span role="status">Всего: {data.total.toLocaleString('ru-RU')}</span>
            {data.total > limit && (
              <>
                <button disabled={page === 1} onClick={() => change(filters, page - 1)}>
                  Назад
                </button>
                Страница {page} из {Math.ceil(data.total / limit)}
                <button
                  disabled={offset + limit >= data.total}
                  onClick={() => change(filters, page + 1)}
                >
                  Далее
                </button>
              </>
            )}
          </div>
          {!data.items.length ? (
            <p>{filterCount ? 'Ничего не найдено. Сбросьте фильтры.' : 'Нет доступных отчётов.'}</p>
          ) : compact ? (
            <ul aria-label="Список отчётов">{rows}</ul>
          ) : (
            <table aria-label="Список отчётов">
              <thead>
                <tr>
                  <th>Отчёт</th>
                  <th>Состояние</th>
                  <th>{detailLabel}</th>
                  {showCommands && <th>Управление</th>}
                </tr>
              </thead>
              <tbody>{rows}</tbody>
            </table>
          )}
        </>
      )}
    </section>
  );
}
