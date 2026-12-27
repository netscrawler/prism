import { DeliveryWarning } from '../../../shared/ui/DeliveryWarning';
import { RecipientLimit, DisabledCron } from '../../../entities/report';
import { channels } from '../../../shared/recipients';
import type { GetDeliveryVersionResponse, ReportOutputViewer } from '../../../shared/api';

export function ManualRun({
  outputs,
  delivery,
  html,
  text,
}: {
  outputs: ReportOutputViewer[];
  delivery: GetDeliveryVersionResponse;
  html: boolean;
  text?: string;
}) {
  const { recipients, disabled_crons, hidden_disabled_crons } = delivery;
  const { dedup, evaluation } = text ? JSON.parse(text) : {};
  return (
    <>
      <div>
        <strong>Выходы</strong>
        <ul>
          {outputs.map(({ node_id, title, formats }) => (
            <li key={node_id}>
              {title === node_id ? title : title + ' · ' + node_id} · {formats.join(', ')}
            </li>
          ))}
        </ul>
      </div>
      {disabled_crons?.map((name) => (
        <DisabledCron key={name} name={name} />
      ))}
      {hidden_disabled_crons && <DisabledCron />}
      {recipients.length > 0 && text && (
        <div>
          <strong>Получатели</strong>
          <ul>
            {recipients.map(({ name, type, delivery_issue }) => (
              <li key={name}>
                {name} · {channels[type]}
                {delivery_issue && <RecipientLimit issue={delivery_issue} />}
              </li>
            ))}
          </ul>
        </div>
      )}
      {recipients.length > 0 && !text && (
        <>
          <p>Список получателей и условия отправки вам недоступны.</p>
          {recipients.some((p) => p.delivery_issue) && (
            <DeliveryWarning issue={{ reason: 'unavailable' }}>
              Есть получатели, которым отправка недоступна даже при ручном запуске.
            </DeliveryWarning>
          )}
        </>
      )}
      {!recipients.length && (
        <p>
          Получателей нет.{' '}
          {html
            ? 'Внешней доставки не будет.'
            : 'Добавьте получателя или выход HTML и сохраните отчёт.'}
        </p>
      )}
      <p>
        Запуск охватит все выходы.{' '}
        {text && (
          <>
            {evaluation
              ? 'Сервер проверит условие отправки (evaluation).'
              : 'Условие отправки (evaluation) не задано.'}{' '}
            Защита от повторов (dedup) {dedup ? 'включена' : 'выключена'}.
          </>
        )}{' '}
        {html && 'Если HTML сформируется, он появится в истории отчёта.'}
      </p>
      <p>
        При приёме запуска сервер проверит получателей и их адреса. Если они изменились, потребуется
        новое подтверждение.
      </p>
    </>
  );
}
