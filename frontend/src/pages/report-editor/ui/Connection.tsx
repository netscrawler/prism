import { Link } from 'react-router';
import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useSessionState } from '../../../entities/session';
import type { EditorComponent, EditorDictionaries } from '../../../shared/api';
import { Confirm } from '../../../shared/ui/Confirm';
import { httpReferences, targetHost, matchesHost } from '../api/httpReferences';
import styles from './Graph.module.css';

type Entries = EditorDictionaries['connections'];
export function connectionLabels(items: Entries) {
  const labels = new Map<Entries[number], string>();
  const groups = new Map<string, Entries>();
  for (const item of items) {
    const scope = item.scope === 'report' ? 'Только этот отчёт' : 'Личное';
    const label = [item.display_name ?? item.name, item.kind, scope].join(' · ');
    const group = groups.get(label) ?? [];
    group.push(item);
    groups.set(label, group);
  }
  for (const [label, group] of groups) {
    let size = 6;
    while (
      group.length > 1 &&
      size < 36 &&
      new Set(group.map((item) => item.id.slice(0, size))).size < group.length
    )
      size++;
    for (const item of group)
      labels.set(item, group.length === 1 ? label : label + ' · ' + item.id.slice(0, size));
  }
  return labels;
}

type Props = {
  component: EditorComponent;
  dictionaries: EditorDictionaries;
  connection?: string;
  properties: Record<string, unknown>;
  readOnly: boolean;
  onChange: (changes: Record<string, string | undefined>) => void;
};

export function Connection({
  component,
  dictionaries,
  connection,
  properties,
  readOnly,
  onChange,
}: Props) {
  const [confirm, setConfirm] = useState<'named' | 'url'>();
  const rule = component.connection;
  const http = rule.inline_property === 'card_uuid';
  const direct = http && typeof properties.card_uuid === 'string';
  const address = direct ? String(properties.card_uuid) : '';
  const conflict = direct && connection !== undefined;
  const target = targetHost(address);
  const choices = dictionaries.connections.filter((c) => rule.kinds.includes(c.kind));
  const labels = connectionLabels(choices);
  const selected = connection ?? rule.default;
  const unknown = !!selected && !choices.some((c) => c.name === selected);
  const required = rule.required || http;
  function switchMode(next: 'url' | 'named') {
    setConfirm(undefined);
    onChange(
      next === 'named' ? { card_uuid: undefined } : { connection: undefined, card_uuid: address },
    );
  }
  return (
    <>
      {http && (
        <label>
          Способ подключения
          <select
            aria-label="Способ подключения"
            name={conflict ? '/connection' : undefined}
            value={conflict ? '' : direct ? 'url' : 'named'}
            onChange={(event) => {
              const next = event.target.value === 'named' ? 'named' : 'url';
              if (next === 'named' ? address : connection) setConfirm(next);
              else switchMode(next);
            }}
          >
            {conflict && (
              <option disabled value="">
                Выберите один способ
              </option>
            )}
            <option value="named">Именованное подключение</option>
            <option value="url">Прямой URL</option>
          </select>
        </label>
      )}
      {direct ? (
        <>
          <label>
            Прямой URL
            <input
              type="url"
              name="/properties/card_uuid"
              required
              autoComplete="off"
              spellCheck={false}
              value={address}
              aria-invalid={!target}
              onChange={(e) => onChange({ card_uuid: e.target.value })}
            />
          </label>
          {!target && (
            <p className={styles.error}>Укажите URL HTTP или HTTPS без логина и пароля.</p>
          )}
          {conflict && (
            <p className={styles.error}>Заданы два адреса. Выберите один способ подключения.</p>
          )}
        </>
      ) : (
        <>
          <label>
            Подключение{required ? ' *' : ''}
            <select
              aria-label="Подключение"
              name="/connection"
              required={required}
              value={connection ?? ''}
              aria-invalid={unknown || (required && !connection)}
              onChange={(e) => onChange({ connection: e.target.value || undefined })}
            >
              <option value="">
                {rule.default ? 'По умолчанию · ' + rule.default : 'Выберите подключение'}
              </option>
              {unknown && connection && (
                <option disabled value={connection}>
                  {connection} · недоступно
                </option>
              )}
              {choices.map((item) => (
                <option key={item.id ?? item.name} value={item.name}>
                  {labels.get(item)}
                </option>
              ))}
            </select>
          </label>
          {unknown && (
            <p className={styles.error}>
              Подключение «{selected}» недоступно или имеет неподходящий вид. Ожидается{' '}
              {rule.kinds.join(', ')}.
            </p>
          )}
        </>
      )}
      {http && (
        <Secret
          direct={direct}
          names={dictionaries.secrets}
          ids={dictionaries.secret_ids}
          compatible={
            !direct &&
            connection &&
            !unknown &&
            Object.hasOwn(dictionaries.http_secrets ?? {}, connection)
              ? dictionaries.http_secrets[connection]
              : undefined
          }
          target={target}
          secret={typeof properties.secret === 'string' ? properties.secret : ''}
          onChange={onChange}
        />
      )}
      {http && !readOnly && <Link to="/secrets">HTTP-авторизация в подключениях</Link>}
      {confirm && !readOnly && (
        <Confirm
          title="Сменить способ подключения?"
          action="Переключить"
          onCancel={() => setConfirm(undefined)}
          onConfirm={() => switchMode(confirm)}
        >
          <p>
            Будет удалено поле{' '}
            {confirm === 'named'
              ? 'прямого URL (card_uuid)'
              : 'именованного подключения (connection)'}
            . Проверьте соответствие секрета новому хосту.
          </p>
        </Confirm>
      )}
    </>
  );
}

function Secret({
  direct,
  names,
  ids,
  compatible,
  target,
  secret,
  onChange,
}: {
  direct: boolean;
  names: string[];
  ids: EditorDictionaries['secret_ids'];
  compatible?: string[];
  target: ReturnType<typeof targetHost>;
  secret: string;
  onChange: Props['onChange'];
}) {
  const { version, clearFailure } = useSessionState();
  const { data, error, isLoading, refetch } = useQuery({
    queryKey: ['http-references', version],
    enabled: !!(names.length || secret) && !!target,
    queryFn: ({ signal }) => httpReferences(signal),
    retry: false,
    gcTime: 0,
  });
  const allowed = new Set(names);
  const metadata = error ? [] : (data ?? []);
  const choices: { name: string; host?: string }[] = target
    ? metadata.filter((s) => allowed.has(s.name) && matchesHost(s.host, target))
    : (compatible ?? []).filter((name) => allowed.has(name)).map((name) => ({ name }));
  if (target && data && !error) {
    const visible = new Set(data.map((row) => row.name));
    for (const name of names) if (!visible.has(name)) choices.push({ name });
  }
  const missing = !!secret && !choices.some((s) => s.name === secret);
  return (
    <>
      <label>
        Секрет
        <select
          aria-label="Секрет"
          name="/properties/secret"
          value={secret}
          disabled={!choices.length && !secret}
          aria-invalid={missing && !isLoading}
          onChange={(e) => onChange({ secret: e.target.value || undefined })}
        >
          <option value="">{direct ? 'Без секрета' : 'Из подключения'}</option>
          {missing && (
            <option disabled value={secret}>
              {secret} · не проверен
            </option>
          )}
          {choices.map(({ name, host }) => (
            <option key={ids?.[name] ?? name} value={name}>
              {name}
              {host ? ' · ' + host : target && ' · хост проверит сервер'}
            </option>
          ))}
        </select>
      </label>
      {target && isLoading ? (
        <p role="status">Загружаем хосты секретов…</p>
      ) : target && error ? (
        <section role="alert">
          <p>{error.message} Хост секрета не проверен.</p>
          <button
            type="button"
            onClick={() => {
              clearFailure('/api/v1/secrets');
              void refetch();
            }}
          >
            Повторить
          </button>
        </section>
      ) : missing ? (
        <p className={styles.error}>
          Секрет недоступен или не подходит для этого хоста. Выберите другой или снимите привязку.
        </p>
      ) : (
        !choices.length && (target || compatible) && <p>Нет секретов для этого хоста.</p>
      )}
    </>
  );
}
