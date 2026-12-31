import { useQuery } from '@tanstack/react-query';
import { Fragment, useState } from 'react';
import { useSessionState } from '../../../entities/session';
import { listGroups, readError, type GroupListItem, type User } from '../../../shared/api';
import styles from '../../../shared/ui/Resource.module.css';
import form from '../../../shared/ui/ResourceForm.module.css';
import { SecretField } from '../../../shared/ui/SecretField';
import {
  changes,
  issuesFor,
  accessWarning,
  values,
  type Failure,
  type Values,
} from '../model/form';
import { roles, permissions, roleDetails } from './UserInfo';
import css from './UserFields.module.css';

const labels = {
  login: 'Логин',
  display_name: 'Имя',
  email: 'Почта',
  role: 'Роль',
  groups: 'Группы',
  permissions: 'Полномочия',
};
function toggle<T>(items: T[], value: T) {
  return items.includes(value) ? items.filter((item) => item !== value) : [...items, value];
}
type Props = {
  input: Values;
  user?: User;
  self: boolean;
  failure?: Failure;
  disabled: boolean;
  blocked: boolean;
  conflict: boolean;
  onChange: (next: Values) => void;
  onRole: (role: Values['role']) => void;
  onPassword: (entered: boolean) => void;
  onSave: (password?: string) => Promise<void>;
  onMerge: () => void;
  onCancel: () => void;
};
export function UserFields({
  input,
  user,
  self,
  failure,
  disabled,
  blocked,
  conflict,
  onChange,
  onRole,
  onPassword,
  onSave,
  onMerge,
  onCancel,
}: Props) {
  const { version, state, clearFailure } = useSessionState();
  const path = '/api/v1/groups';
  const denied = state.failure?.path === path;
  const groups = useQuery<GroupListItem[]>({
    queryKey: ['groups', version, 'users'],
    retry: false,
    gcTime: 0,
    enabled: (query) =>
      !query.state.error &&
      state.status === 'authenticated' &&
      state.me.role === 'admin' &&
      !denied,
    queryFn: async ({ signal }): Promise<GroupListItem[]> => {
      const result = await listGroups({ signal });
      if (!result.data) throw readError(result);
      return result.data.items ?? [];
    },
  });
  const [validate, setValidate] = useState(false);
  const [passwordLength, setPasswordLength] = useState(0);
  const issues = validate ? issuesFor(input, user ? undefined : passwordLength, failure) : [];
  const current = values(user);
  const warning = accessWarning(user, input);
  const options = groups.data ?? [];
  const names = new Map(options.map((group) => [group.id, group.name]));
  const missing = input.groups.filter((id) => !names.has(id));
  const canSave = !blocked && groups.isSuccess && !denied && !missing.length;
  function show(key: keyof Values, data: Values) {
    if (key === 'role') return roles[data.role];
    if (key === 'permissions')
      return data.permissions.map((p) => permissions[p]).join(', ') || 'Нет';
    if (key === 'groups') return data.groups.map((id) => names.get(id) ?? id).join(', ') || 'Нет';
    return data[key] || '—';
  }
  function field(key: string, hint?: string) {
    const invalid = issues.some((i) => i.key === key);
    return {
      id: 'user-' + key,
      'aria-invalid': invalid,
      'aria-describedby': [hint, invalid && 'error-' + key].filter(Boolean).join(' ') || undefined,
    };
  }
  function message(key: string) {
    const issue = issues.find((i) => i.key === key);
    return (
      issue && (
        <p role="alert" id={'error-' + key}>
          {issue.message}
        </p>
      )
    );
  }
  return (
    <>
      {conflict && (
        <div className={styles.conflict}>
          <h3>Сверьте изменения перед повторной записью</h3>
          {changes(input, current).length ? (
            <dl className={styles.values}>
              {changes(input, current).map((key) => (
                <Fragment key={key}>
                  <dt>{labels[key]}</dt>
                  <dd>
                    В форме — {show(key, input)}
                    <br />
                    На сервере — {show(key, current)}
                  </dd>
                </Fragment>
              ))}
            </dl>
          ) : (
            <p>Значения совпадают.</p>
          )}
          <div className={form.actions}>
            <button onClick={onCancel}>Принять версию сервера</button>
            <button onClick={onMerge}>Перенести изменения</button>
          </div>
        </div>
      )}
      <form
        className={form.form}
        noValidate
        autoComplete="off"
        onSubmit={(event) => {
          event.preventDefault();
          const password = user
            ? undefined
            : String(new FormData(event.currentTarget).get('password') ?? '');
          const length = password === undefined ? undefined : Array.from(password).length;
          const errors = issuesFor(input, length);
          setValidate(true);
          setPasswordLength(length ?? 0);
          if (!errors.length && canSave) void onSave(password);
        }}
        onInput={(event) => {
          const target = event.target;
          if (target instanceof HTMLInputElement && target.type === 'password') {
            setPasswordLength(Array.from(target.value).length);
            onPassword(!!target.value);
            onChange(input);
          }
        }}
      >
        <fieldset disabled={disabled || conflict}>
          {issues.length > 0 && (
            <div role="alert">
              Проверьте поля
              <ul>
                {issues.map((issue) => (
                  <li key={issue.key}>
                    <button
                      type="button"
                      onClick={(event) => {
                        const target = event.currentTarget.form?.elements.namedItem(issue.key);
                        if (target instanceof HTMLElement) target.focus();
                        else document.getElementById('user-' + issue.key)?.focus();
                      }}
                    >
                      {issue.message}
                    </button>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {!user && (
            <>
              <h3>Данные для входа</h3>
              <div className={css.pair}>
                <div>
                  <label>
                    Логин *
                    <input
                      {...field('login', 'login-help')}
                      value={input.login}
                      required
                      onChange={(e) => onChange({ ...input, login: e.target.value })}
                    />
                  </label>
                  <p id="login-help">
                    От 3 до 64 символов. Латинские буквы, цифры, точка, дефис и подчёркивание.
                  </p>
                  {message('login')}
                </div>
                <div>
                  <SecretField
                    path="password"
                    label="Начальный пароль *"
                    required
                    invalid={field('password')['aria-invalid']}
                    describedBy={field('password', 'password-help')['aria-describedby']}
                  />
                  <p id="password-help">
                    От 12 до 128 символов. При первом входе потребуется сменить пароль.
                  </p>
                  {message('password')}
                </div>
              </div>
            </>
          )}
          <h3>Сведения о пользователе</h3>
          <div className={css.pair}>
            <div>
              <label>
                Имя *
                <input
                  {...field('display_name')}
                  required
                  value={input.display_name}
                  onChange={(e) => onChange({ ...input, display_name: e.target.value })}
                />
              </label>
              {message('display_name')}
            </div>
            <div>
              <label>
                Почта
                <input
                  {...field('email')}
                  type="email"
                  value={input.email}
                  onChange={(e) => onChange({ ...input, email: e.target.value })}
                />
              </label>
              {message('email')}
            </div>
          </div>
          <h3>Доступ</h3>
          <label>
            Роль *
            <select
              {...field('role', warning ? 'role-help role-warning' : 'role-help')}
              required
              disabled={self}
              value={input.role}
              onChange={(e) => onRole(e.target.value as Values['role'])}
            >
              {(['viewer', 'editor', 'admin'] as const).map((role) => (
                <option key={role} value={role}>
                  {roles[role]}
                </option>
              ))}
            </select>
          </label>
          {message('role')}
          {self && <p>Собственную роль изменить нельзя.</p>}
          <p id="role-help" className={input.role === 'editor' ? styles.warning : undefined}>
            {roleDetails[input.role]}
            {input.role === 'editor' &&
              ' Возможен доступ к файлам сервера. Выдавайте роль только доверенным пользователям.'}
          </p>
          {warning && (
            <p id="role-warning" role="status" className={styles.warning}>
              {warning}
            </p>
          )}
          {input.role === 'editor' && (
            <>
              <h3>Дополнительные полномочия</h3>
              <div className={form.actions} {...field('permissions')} tabIndex={-1}>
                {(['publish_reports', 'manage_delivery'] as const).map((p) => (
                  <label key={p} className={css.check}>
                    <input
                      type="checkbox"
                      aria-describedby={p === 'manage_delivery' ? 'delivery-help' : undefined}
                      checked={input.permissions.includes(p)}
                      onChange={() =>
                        onChange({ ...input, permissions: toggle(input.permissions, p) })
                      }
                    />
                    {permissions[p]}
                  </label>
                ))}
              </div>
              <p id="delivery-help">
                Для правки получателя нужны «Управление доставкой» и права на просмотр и изменение
                получателя. Для выбора в отчёте достаточно права использования получателя. Для
                запуска сохранённого отчёта нужны права на сам отчёт. Управление доставкой и доступ
                к получателю для запуска не требуются.
              </p>
            </>
          )}
          {message('permissions')}
          <h3>Группы доступа</h3>
          {groups.isFetching && <p role="status">Загружаем группы…</p>}
          {denied ? (
            <button
              type="button"
              onClick={() => {
                clearFailure(path);
                void groups.refetch();
              }}
            >
              Повторить загрузку групп
            </button>
          ) : groups.error ? (
            <div role="alert">
              {groups.error.message}
              <button type="button" onClick={() => void groups.refetch()}>
                Повторить загрузку групп
              </button>
            </div>
          ) : (
            groups.data && (
              <div {...field('groups')} className={css.groups} tabIndex={-1}>
                {!options.length && <p>Нет доступных групп.</p>}
                {options.map(({ id, name }) => (
                  <label className={css.check} key={id}>
                    <input
                      type="checkbox"
                      checked={input.groups.includes(id)}
                      onChange={() => onChange({ ...input, groups: toggle(input.groups, id) })}
                    />
                    {name}
                  </label>
                ))}
                {missing.map((id) => (
                  <button
                    type="button"
                    key={id}
                    onClick={() => onChange({ ...input, groups: toggle(input.groups, id) })}
                  >
                    Убрать недоступную группу {id}
                  </button>
                ))}
              </div>
            )
          )}
          {message('groups')}
          <div className={form.actions}>
            <button className={form.save} disabled={!canSave}>
              {user ? 'Сохранить' : 'Создать'}
            </button>
            {user && changes(current, input).length > 0 && (
              <button
                type="button"
                onClick={() => {
                  setValidate(false);
                  onCancel();
                }}
              >
                Отменить правки
              </button>
            )}
          </div>
        </fieldset>
      </form>
    </>
  );
}
