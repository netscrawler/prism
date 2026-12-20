import { CircleAlert } from 'lucide-react';
import { Link } from 'react-router';
import type { apiError } from '../api';
import { linkTo, routePattern } from '../routes';
import { RequestId } from './RequestId';

type Failure = ReturnType<typeof apiError>;

const paths = {
  alert_rule: ['Правило оповещений', '/alert-rules/:id'],
  report: ['Отчёт', '/reports/:id/edit'],
  connection: ['Подключение', '/connections/:id'],
  run: ['Запуск', '/runs/:id'],
  recipient: ['Получатель', '/recipients/:id'],
} as const;

export function CommandError({ failure }: { failure: Failure }) {
  let message = failure.message;
  if (failure.error === 'connection_name_conflict')
    message = 'Подключение с таким именем и видом уже существует.';
  if (failure.error === 'secret_name_conflict') message = 'Выберите другое имя секрета.';
  const wait = Number(failure.retryAfter);
  return (
    <div role="alert">
      <CircleAlert aria-hidden size={15} /> {message}
      {failure.status === 429 && wait > 0 && ' Повторите через ' + wait + ' с.'}
      {failure.dependencies.map(({ type, id }) => (
        <div key={type + id}>
          {type === 'alert_rule' && routePattern('/alert-rules/' + id) !== paths.alert_rule[1] ? (
            'Правило оповещений ' + id
          ) : (
            <Link to={linkTo(paths[type][1], { id })}>
              {paths[type][0]} {id}
            </Link>
          )}
        </div>
      ))}
      {failure.truncated && <p>Показаны не все зависимости.</p>}
      {failure.requestId && <RequestId requestId={failure.requestId} />}
    </div>
  );
}
