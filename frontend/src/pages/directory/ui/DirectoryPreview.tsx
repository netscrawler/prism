import { CircleAlert, LoaderCircle } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useSessionState } from '../../../entities/session';
import {
  fieldSummary,
  previewLdapMappings,
  readError,
  type Group,
  type LdapMappingPreview,
} from '../../../shared/api';
import styles from '../../../shared/ui/Resource.module.css';
import { permissions, roles, type useDirectoryStatus } from '../model';

export function DirectoryPreview({
  groups,
  directory,
}: {
  groups: Group[];
  directory: ReturnType<typeof useDirectoryStatus>;
}) {
  const { configured, loading, refresh } = directory;
  const blocked = loading || configured === false;
  const { clearFailure } = useSessionState();
  const [login, setLogin] = useState('');
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<LdapMappingPreview>();
  const [failure, setFailure] = useState<string>();
  const input = useRef<HTMLInputElement>(null);
  const pending = useRef<AbortController | null>(null);
  useEffect(() => () => pending.current?.abort(), []);

  function change(value: string) {
    pending.current?.abort();
    pending.current = null;
    setBusy(false);
    setResult(undefined);
    setFailure(undefined);
    setLogin(value);
  }

  async function check() {
    if (pending.current || blocked) return;
    const value = login.trim();
    if (!value || [...value].length > 256) {
      setFailure('Введите логин длиной от 1 до 256 символов.');
      input.current?.focus();
      return;
    }
    clearFailure('/api/v1/ldap-mappings/preview');
    pending.current = new AbortController();
    const { signal } = pending.current;
    setBusy(true);
    setFailure(undefined);
    setResult(undefined);
    const response = await previewLdapMappings({ body: { login: value }, signal }).catch(
      () => undefined,
    );
    if (signal.aborted) return;
    const error = response?.data
      ? null
      : readError({ error: response?.error, response: response?.response });
    const current = error?.code === 'ldap_unavailable' ? await refresh() : undefined;
    if (signal.aborted) return;
    pending.current = null;
    setBusy(false);
    if (!error) {
      setResult(response?.data);
      return;
    }
    if (current === false) return;
    let message = error.message;
    if (error.status === 404) message = 'Логин не найден в AD.';
    else if (error.code === 'ldap_unavailable')
      message = current
        ? 'Каталог AD временно недоступен. Повторите проверку позже.'
        : 'Каталог AD недоступен. Причину установить не удалось.';
    else if (error.fields.length) message = error.fields.map(fieldSummary).join(' ');
    setFailure(message);
    if (error.status === 404 || error.fields.length) input.current?.focus();
  }

  return (
    <>
      <h3>Проверка прав по логину</h3>
      <p>
        Проверка использует действующие правила и не меняет учётную запись. Несохранённые правки не
        учитываются.
      </p>
      <div role="status" id="directory-status">
        {loading && (
          <p>
            <LoaderCircle size={15} aria-hidden /> Проверяем настройку AD…
          </p>
        )}
        {!loading && !configured && (
          <>
            <p>
              <CircleAlert size={15} aria-hidden />{' '}
              {configured === false
                ? 'Каталог отключён. Настройте подключение к AD.'
                : 'Настройка AD неизвестна. Можно проверить логин вручную.'}
            </p>
            <button
              type="button"
              disabled={busy}
              onClick={() => {
                change(login);
                void refresh();
              }}
            >
              Обновить статус AD
            </button>
          </>
        )}
      </div>
      <form
        className={styles.filters}
        noValidate
        onSubmit={(event) => {
          event.preventDefault();
          void check();
        }}
      >
        <label>
          Логин AD
          <input
            ref={input}
            disabled={blocked}
            required
            autoComplete="off"
            spellCheck={false}
            value={login}
            onChange={(event) => change(event.target.value)}
            aria-describedby={failure ? 'directory-status preview-error' : 'directory-status'}
          />
        </label>
        <button disabled={busy || blocked}>Проверить логин</button>
      </form>
      {busy && !loading && (
        <p role="status">
          <LoaderCircle size={15} aria-hidden /> Проверяем права…
        </p>
      )}
      {failure && (
        <div role="alert" id="preview-error">
          <CircleAlert size={15} aria-hidden /> {failure}
        </div>
      )}
      <div aria-live="polite">
        {result && (
          <section aria-label="Результат проверки">
            <h3>Права по действующим правилам</h3>
            <dl className={styles.values}>
              <dt>Роль</dt>
              <dd>{result.role === 'none' ? 'Роль не назначена' : roles[result.role]}</dd>
              <dt>Группы доступа</dt>
              <dd>
                {result.groups
                  .map((id) => groups.find((group) => group.id === id)?.name ?? id)
                  .join(', ') || 'Нет'}
              </dd>
              <dt>Полномочия редактора</dt>
              <dd>
                {result.role === 'editor'
                  ? result.permissions.map((key) => permissions[key]).join(', ') || 'Нет'
                  : 'Не применяются'}
              </dd>
            </dl>
            <h3>Группы AD</h3>
            {result.ad_groups.length ? (
              <ul>
                {result.ad_groups.map(({ guid, dn }) => (
                  <li key={guid}>
                    {dn}
                    <br />
                    <code>{guid}</code>
                  </li>
                ))}
              </ul>
            ) : (
              <p>Групп AD нет.</p>
            )}
          </section>
        )}
      </div>
      <p>
        Администратор имеет приоритет над редактором, редактор — над зрителем. Дополнительные
        полномочия применяются только к редактору.
      </p>
    </>
  );
}
