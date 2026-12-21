import type { ReportOutputViewer } from '../../../shared/api';
import styles from './SavedRun.module.css';

export type Selection = { nodes: string[]; telegram: boolean };

export function TestRun({
  outputs,
  selection,
  linked,
  canDeliver,
  onChange,
}: {
  outputs: ReportOutputViewer[];
  selection: Selection;
  linked: boolean;
  canDeliver: boolean;
  onChange: (selection: Selection) => void;
}) {
  const { nodes, telegram } = selection;
  return (
    <>
      <p>
        Результат получите только вы. Условие отправки и защита от повторов не применяются, боевое
        состояние не изменится.
      </p>
      <fieldset className={styles.choices}>
        <legend>Выходы</legend>
        {outputs.map(({ node_id: id, title, formats }) => (
          <label key={id}>
            <input
              type="checkbox"
              checked={nodes.includes(id)}
              onChange={(event) =>
                onChange({
                  telegram,
                  nodes: event.target.checked
                    ? [...nodes, id]
                    : nodes.filter((node) => node !== id),
                })
              }
            />
            {title} · {id} · {formats.join(', ')}
          </label>
        ))}
      </fieldset>
      <fieldset className={styles.choices}>
        <legend>Куда отправить</legend>
        <label>
          <input
            type="radio"
            name="destination"
            checked={!telegram}
            onChange={() => onChange({ nodes, telegram: false })}
          />
          Файл
        </label>
        <label>
          <input
            type="radio"
            name="destination"
            checked={telegram}
            disabled={!linked}
            onChange={() => onChange({ nodes, telegram: true })}
          />
          Личный Telegram
        </label>
        {!linked && <p>Привяжите Telegram в профиле.</p>}
        {telegram && outputs.some((o) => nodes.includes(o.node_id) && o.dashboard) && (
          <p>
            HTML не отправляется в Telegram.
            {!canDeliver && ' Выберите выход с другим форматом.'}
          </p>
        )}
      </fieldset>
    </>
  );
}
