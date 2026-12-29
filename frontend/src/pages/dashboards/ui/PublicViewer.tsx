import { useState } from 'react';
import { readError, viewPublicDashboard } from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { AuthInput } from '../../../shared/ui/AuthInput';
import { Failure } from '../../../shared/ui/Failure';
import auth from '../../../shared/ui/AuthForm.module.css';
import { PublicAccess } from '../api/useDashboardRequest';
import type { Values } from '../model/filters';
import { Board } from './Viewer';
import css from './Viewer.module.css';

export function PublicViewer({ token }: { token: string }) {
  const [{ password, attempt }, setAccess] = useState<{ password?: string; attempt: number }>({
    attempt: 0,
  });
  const [values, apply] = useState<Values>({});
  const [failure, setFailure] = useState<Error>();
  const { data, error, refetch, isFetching } = useSourceQuery(
    ['public-dashboard', attempt],
    true,
    async (signal) => {
      const response = await viewPublicDashboard({
        path: { token },
        body: { password, panels: [] },
        signal,
      });
      if (!response.data) throw readError(response);
      return response.data;
    },
  );
  if (isFetching) return <p role="status">Загружаем дашборд…</p>;
  const problem = failure ?? error;
  if (problem && 'status' in problem && problem.status === 401)
    return (
      <form
        className={auth.form + ' ' + auth.login + ' ' + css.password}
        method="post"
        onSubmit={(event) => {
          event.preventDefault();
          setFailure(undefined);
          setAccess({
            password: String(new FormData(event.currentTarget).get('password')),
            attempt: attempt + 1,
          });
        }}
      >
        <h2>Доступ к дашборду</h2>
        <AuthInput
          name="password"
          type="password"
          autoComplete="current-password"
          label="Пароль ссылки"
          autoFocus
        />
        {attempt > 0 && (
          <p role="alert" className={auth.error}>
            Неверный пароль. Попробуйте ещё раз.
          </p>
        )}
        <button className={auth.submit}>Открыть дашборд</button>
      </form>
    );
  if (problem)
    return (
      <Failure
        error={
          'status' in problem && problem.status === 422
            ? new Error(
                'Параметры дашборда недоступны. Повторите запрос или обратитесь к автору ссылки.',
              )
            : problem
        }
        retry={() => {
          setFailure(undefined);
          apply({});
          void refetch();
        }}
      />
    );
  if (!data) return null;
  return (
    <PublicAccess value={{ token, password }}>
      <Board
        id=""
        result={data}
        values={values}
        apply={apply}
        restart={(failure) => (failure ? setFailure(failure) : void refetch())}
        back={null}
      />
    </PublicAccess>
  );
}
