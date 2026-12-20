export function ManualRun({
  people,
  html,
  text,
}: {
  people: string[];
  html: boolean;
  text: string;
}) {
  const { dedup, evaluation } = JSON.parse(text);
  return (
    <>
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
