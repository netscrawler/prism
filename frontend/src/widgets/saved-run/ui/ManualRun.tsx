import type { ReportOutputViewer } from '../../../shared/api';

export function ManualRun({
  outputs,
  people,
  html,
  text,
}: {
  outputs: ReportOutputViewer[];
  people?: string[];
  html: boolean;
  text?: string;
}) {
  if (!text || !people)
    return (
      <p>
        Отчёт уйдёт всем настроенным получателям. Список получателей и условия отправки вам
        недоступны. Запуск охватит все выходы.
      </p>
    );
  const { dedup, evaluation } = JSON.parse(text);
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
      {people.length ? (
        <div>
          <strong>Получатели</strong>
          <ul>
            {people.map((person) => (
              <li key={person}>{person}</li>
            ))}
          </ul>
        </div>
      ) : (
        <p>
          Получателей нет.{' '}
          {html
            ? 'Внешней доставки не будет.'
            : 'Добавьте получателя или выход HTML и сохраните отчёт.'}
        </p>
      )}
      <p>
        Запуск охватит все выходы.{' '}
        {evaluation
          ? 'Сервер проверит условие отправки (evaluation).'
          : 'Условие отправки (evaluation) не задано.'}{' '}
        Защита от повторов (dedup) {dedup ? 'включена' : 'выключена'}.{' '}
        {html && 'При успешном формировании HTML возможна запись в историю отчёта.'}
      </p>
      <p>Сервер определит окончательный состав получателей и настройки при принятии запуска.</p>
    </>
  );
}
