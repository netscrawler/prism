import { CircleAlert, LoaderCircle } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useSessionState } from '../../../entities/session';
import {
  previewLdapMappings,
  readError,
  type Group,
  type LdapMappingPreview,
} from '../../../shared/api';
import { RequestId } from '../../../shared/ui/RequestId';
import styles from '../../../shared/ui/Resource.module.css';
import { permissions, roles } from '../model';

export function DirectoryPreview({ groups }: { groups: Group[] }) {
  const { clearFailure } = useSessionState();
  const [login, setLogin] = useState('');
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<LdapMappingPreview>();
  const [failure, setFailure] = useState<{ message: string; requestId?: string | null }>();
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
    if (pending.current) return;
    const value = login.trim();
    if (!value || [...value].length > 256) {
      setFailure({ message: 'Введите логин длиной от 1 до 256 символов.' });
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
    pending.current = null;
    setBusy(false);
    if (response?.data) {
      setResult(response.data);
      return;
    }
    const error = readError({ error: response?.error, response: response?.response });
    let message = error.message;
    if (error.status === 404) message = 'Логин не найден в AD.';
    else if (error.code === 'ldap_unavailable')
      message = 'Каталог AD отключён или недоступен. Повторите проверку позже.';
    else if (error.fields.length)
      message = error.fields.map((field) => field.message || field.code).join(' ');
    setFailure({ message, requestId: error.requestId });
    if (error.status === 404 || error.fields.length) input.current?.focus();
  }

  return (
    <>
      <h3>Проверка прав по логину</h3>
      <p>
        Проверка использует действующие правила и не меняет учётную запись. Несохранённые правки не
        учитываются.
      </p>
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
            required
            autoComplete="off"
            spellCheck={false}
            value={login}
            onChange={(event) => change(event.target.value)}
            aria-describedby={failure ? 'preview-error' : undefined}
          />
        </label>
        <button disabled={busy}>Проверить логин</button>
      </form>
      {busy && (
        <p role="status">
          <LoaderCircle size={15} aria-hidden /> Проверяем права…
        </p>
      )}
      {failure && (
        <div role="alert" id="preview-error">
          <CircleAlert size={15} aria-hidden /> {failure.message}
          {failure.requestId && <RequestId requestId={failure.requestId} />}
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
