import { DeliveryWarning } from '../../../shared/ui/DeliveryWarning';
import { useDebouncedValue } from '@mantine/hooks';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { CircleAlert, CircleCheck, CircleMinus, LoaderCircle, Plus, RefreshCw } from 'lucide-react';
import { useEffect, useLayoutEffect, useState } from 'react';
import { Link } from 'react-router';
import { useListReturn, useSessionState } from '../../../entities/session';
import {
  pageParams,
  type AlertRule,
  type Chat,
  type Cron,
  type Recipient,
  type ConnectionKind,
  type Connection,
  type ListAlertRulesData,
  type ListConnectionsData,
  type ScriptListItem,
  type SecretMetadata,
} from '../../../shared/api';
import { channels, membershipState } from '../../../shared/recipients';
import { linkTo } from '../../../shared/routes';
import { Reports } from '../../../shared/ui/Reports';
import styles from '../../../shared/ui/Resource.module.css';

const sections = {
  connections: {
    title: 'Подключения',
    create: 'Создать подключение',
    search: 'Имя подключения',
    loading: 'Загружаем подключения…',
    empty: 'Подключений пока нет.',
    column: 'Вид',
    origin: { fromConnections: true },
  },
  secrets: {
    title: 'HTTP-авторизация',
    create: 'Создать секрет',
    search: 'Имя секрета',
    loading: 'Загружаем секреты…',
    empty: 'Секретов пока нет.',
    column: 'Хост',
    origin: { fromSecrets: true },
  },
  recipients: {
    title: 'Получатели',
    create: 'Создать получателя',
    search: 'Имя получателя',
    loading: 'Загружаем получателей…',
    empty: 'Получателей пока нет.',
    column: 'Канал',
    origin: { fromRecipients: true },
  },
  crons: {
    title: 'Расписания',
    create: 'Создать расписание',
    search: 'Имя расписания',
    loading: 'Загружаем расписания…',
    empty: 'Расписаний пока нет.',
    column: 'Активность',
    origin: { fromCrons: true },
  },
  'alert-rules': {
    title: 'Оповещения',
    create: 'Создать правило',
    search: 'Имя правила',
    loading: 'Загружаем правила…',
    empty: 'Правил оповещений пока нет.',
    column: 'Охват и активность',
    origin: { fromAlerts: true },
  },
  chats: {
    title: 'Чаты',
    create: null,
    search: 'Название или ID платформы',
    loading: 'Загружаем чаты…',
    empty: 'Чатов пока нет.',
    column: 'Участие бота и рассылка',
    origin: { fromChats: true },
  },
  scripts: {
    title: 'Lua',
    create: 'Создать скрипт',
    search: 'Имя скрипта',
    loading: 'Загружаем скрипты…',
    empty: 'Скриптов пока нет.',
    column: 'Связанные отчёты',
    origin: { fromScripts: true },
  },
};

type Resource = AlertRule | Recipient | Chat | Cron | Connection | SecretMetadata | ScriptListItem;

type Props = {
  admin: boolean;
  section: keyof typeof sections;
  kindNames?: Record<ConnectionKind, string>;
  read: (
    query: ListConnectionsData['query'] & ListAlertRulesData['query'],
    signal: AbortSignal,
  ) => Promise<{
    total: number;
    items: Resource[];
  }>;
};

type Filters = { q: string; kind: ConnectionKind | ''; enabled?: boolean; mine?: boolean };
const empty: Filters = { q: '', kind: '' };

export function ResourceList({ admin, section, kindNames, read }: Props) {
  const labels = sections[section];
  const { version, state, clearFailure } = useSessionState();
  const path = '/api/v1/' + section;
  const denied = state.failure?.path === path;
  const client = useQueryClient();
  const [removed, setRemoved] = useState<string>();
  useEffect(() => {
    const queryKey = ['removed', version, section];
    const message = client.getQueryData<string>(queryKey);
    if (!message) return;
    client.removeQueries({ queryKey, exact: true });
    setRemoved(message);
    document.getElementById('resource-search')?.focus();
  }, [client, section, version]);
  const { saved, remember, restore } = useListReturn<Filters>(version);
  const [filters, setFilters] = useState(saved?.filters ?? empty);
  const [page, setPage] = useState(saved?.page ?? 1);
  const [search] = useDebouncedValue(filters.q, 300);
  const { limit } = pageParams();
  const offset = (page - 1) * limit;
  const filtered = filters.q || filters.kind || filters.mine || filters.enabled !== undefined;
  const query = {
    q: filters.q || undefined,
    kind: filters.kind || undefined,
    enabled: filters.enabled,
    mine: filters.mine,
    limit,
    offset,
  };
  const ready = search === filters.q;
  const result = useQuery({
    queryKey: [section, version, query],
    queryFn: ({ signal }) => read(query, signal),
    enabled: ready && !denied,
    refetchOnWindowFocus: ['chats', 'recipients', 'alert-rules'].includes(section),
    gcTime: 0,
    retry: false,
  });
  const { error } = result;
  const data = ready && !error ? result.data : undefined;
  function change(next: Filters, nextPage = 1) {
    remember(document.activeElement?.id || 'resource-search', next, nextPage);
    setFilters(next);
    setPage(nextPage);
  }
  useLayoutEffect(() => {
    if (!data) return;
    const last = pageParams({ offset }, data.total).offset;
    if (offset > last) {
      document.getElementById('resource-search')?.focus();
      change(filters, last / limit + 1);
    } else restore('resource-search');
  }, [data, filters, limit, offset, restore]);

  return (
    <>
      <header className={styles.row}>
        <h2>{labels.title}</h2>
        {section === 'connections' && <Link to="/secrets">HTTP-авторизация</Link>}
        {section === 'secrets' && <Link to="/connections">К подключениям</Link>}
        {admin && labels.create && (
          <Link
            className={styles.create}
            id="create-resource"
            state={labels.origin}
            to={`/${section}/new`}
            onClick={() => remember('create-resource', filters, page)}
          >
            <Plus size={15} aria-hidden /> {labels.create}
          </Link>
        )}
      </header>
      <div className={styles.filters}>
        <label>
          Поиск
          <input
            id="resource-search"
            type="search"
            placeholder={labels.search}
            value={filters.q}
            onChange={(e) => change({ ...filters, q: e.target.value })}
          />
        </label>
        {kindNames && (
          <label>
            Вид
            <select
              aria-label="Вид"
              value={filters.kind}
              onChange={(e) => change({ ...filters, kind: e.target.value as Filters['kind'] })}
            >
              <option value="">Все виды</option>
              {Object.entries(kindNames).map(([kind, name]) => (
                <option key={kind} value={kind}>
                  {name}
                </option>
              ))}
            </select>
          </label>
        )}
        {(section === 'connections' || section === 'secrets') && (
          <label>
            Владение
            <select
              aria-label="Владение"
              value={filters.mine ? 'mine' : ''}
              onChange={(e) => change({ ...filters, mine: e.target.value === 'mine' || undefined })}
            >
              <option value="">Все доступные</option>
              <option value="mine">Мои</option>
            </select>
          </label>
        )}
        {section === 'alert-rules' && (
          <label>
            Активность
            <select
              aria-label="Активность"
              value={String(filters.enabled ?? '')}
              onChange={(e) => {
                const value = e.target.value;
                change({ ...filters, enabled: value === '' ? undefined : value === 'true' });
              }}
            >
              <option value="">Все правила</option>
              <option value="true">Включённые</option>
              <option value="false">Выключенные</option>
            </select>
          </label>
        )}
        {filtered && <button onClick={() => change(empty)}>Сбросить</button>}
        <button
          disabled={!ready || result.isFetching}
          onClick={() => (denied ? clearFailure(path) : void result.refetch())}
        >
          <RefreshCw size={15} aria-hidden />
          Обновить
        </button>
      </div>
      {(section === 'recipients' || section === 'alert-rules') && (
        <p role="status">
          {!denied && removed && (
            <>
              <CircleCheck size={15} aria-hidden /> {removed}
            </>
          )}
        </p>
      )}
      {denied ? null : error ? (
        <div role="alert">
          <CircleAlert size={15} aria-hidden /> {error.message}
        </div>
      ) : !data ? (
        <p role="status">
          <LoaderCircle size={15} aria-hidden /> {labels.loading}
        </p>
      ) : !data.items.length ? (
        <p role="status">{filtered ? 'По заданным условиям ничего не найдено.' : labels.empty}</p>
      ) : (
        <>
          <div className={styles.row}>
            <span role="status">
              Всего: {data.total}
              {result.isFetching && ' · Обновляем…'}
            </span>
            {data.total > limit && (
              <>
                <button disabled={page === 1} onClick={() => change(filters, page - 1)}>
                  Назад
                </button>
                {page} из {Math.ceil(data.total / limit)}
                <button
                  disabled={offset + limit >= data.total}
                  onClick={() => change(filters, page + 1)}
                >
                  Далее
                </button>
              </>
            )}
          </div>
          <table className={styles.list}>
            <thead>
              <tr>
                <th>{section === 'chats' ? 'Чат и ID платформы' : 'Имя'}</th>
                <th>{labels.column}</th>
                <th>Ревизия</th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((row) => (
                <tr key={row.id}>
                  <td>
                    <Link
                      id={'resource-' + row.id}
                      to={linkTo(`/${section}/:id`, { id: row.id })}
                      state={labels.origin}
                      onClick={(e) => remember(e.currentTarget.id, filters, page)}
                    >
                      {'channel' in row ? (
                        <span>
                          {row.title && row.title + ' · '}
                          {row.channel === 'tg' ? 'Telegram' : 'Max'} · {row.type}{' '}
                          <code>{row.chat_id}</code>
                        </span>
                      ) : (
                        row.name
                      )}
                    </Link>
                  </td>
                  <td>
                    {description(row, kindNames)}
                    {'delivery_issue' in row && row.delivery_issue && (
                      <DeliveryWarning issue={row.delivery_issue} />
                    )}
                  </td>
                  <td>{row.revision ?? '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}
    </>
  );
}

const scopes = { all: 'Все отчёты', reports: 'Выбранные отчёты', groups: 'Группы доступа' };

function description(row: Resource, kindNames: Props['kindNames']) {
  if ('enabled' in row) {
    const Icon = row.enabled ? CircleCheck : CircleMinus;
    return (
      <>
        <Icon size={15} aria-hidden /> {'scope' in row && scopes[row.scope.kind] + ' · '}
        {row.enabled ? 'включено' : 'выключено'}
        {'scope' in row && row.owner_missing && ' · приостановлено до назначения владельца'}
      </>
    );
  }
  if ('channel' in row) {
    const { Icon: MembershipIcon, label } = membershipState(row.membership);
    const PermissionIcon = row.active ? CircleCheck : CircleMinus;
    return (
      <>
        <MembershipIcon size={15} aria-hidden /> {label}
        <br />
        <PermissionIcon size={15} aria-hidden />{' '}
        {row.active ? 'Рассылка разрешена' : 'Рассылка запрещена'}
      </>
    );
  }
  if ('type' in row) return channels[row.type];
  if ('kind' in row) return kindNames?.[row.kind];
  if ('host' in row) return row.host;
  return <Reports reports={row.usage} />;
}
