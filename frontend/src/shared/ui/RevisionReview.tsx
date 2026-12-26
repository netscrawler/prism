import { useRef, useState } from 'react';
import styles from './ReportReview.module.css';

export type RevisionField = {
  key: string;
  label: string;
  before: string | undefined;
  local: string | undefined;
  server: string | undefined;
  requireChoice?: boolean;
  sameAsServer?: boolean;
};

function Value({ text }: { text?: string }) {
  if (text === undefined) return <>Нет поля</>;
  if (text === '') return <>Пустая строка</>;
  const first = text.split('\n', 1)[0]!;
  if (text.length > 160 || text.includes('\n'))
    return (
      <details>
        <summary>{first.slice(0, 100)}…</summary>
        <code>{text}</code>
      </details>
    );
  return <code>{text}</code>;
}

export function Changes({ fields }: { fields: RevisionField[] }) {
  return (
    <table className={styles.changes}>
      <thead>
        <tr>
          <th>Поле</th>
          <th>Было</th>
          <th>Станет</th>
        </tr>
      </thead>
      <tbody>
        {fields.map(({ key, label, before, local }) => (
          <tr key={key}>
            <th scope="row">{label}</th>
            <td>
              <Value text={before} />
            </td>
            <td>
              <Value text={local} />
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

type Props = {
  fields: RevisionField[];
  onApply: (selected: Set<string>) => void;
  onDiscard: () => void;
  onCancel?: () => void;
  disabled?: boolean;
  initialChoices?: Map<string, string>;
  onChoose?: (choices: Map<string, string>) => void;
};

export function RevisionReview({
  fields,
  onApply,
  onDiscard,
  onCancel,
  disabled,
  initialChoices,
  onChoose,
}: Props) {
  const [choices, setChoices] = useState(initialChoices ?? new Map<string, string>());
  const cancel = useRef<HTMLButtonElement>(null);
  const [discard, setDiscard] = useState(false);
  const selected = new Set<string>();
  let unresolved = false;
  const rows = fields.map(({ key, label, before, local, server, requireChoice, sameAsServer }) => {
    const editable = !sameAsServer && local !== before && local !== server;
    const required = editable && (requireChoice || server !== before);
    let choice = 'server';
    if (editable) choice = choices.get(key) ?? (required ? '' : 'server');
    if (choice === 'local') selected.add(key);
    if (!choice) unresolved = true;
    return (
      <section key={key} className={styles.field}>
        <strong>{label}</strong>
        <dl>
          <dt>Было</dt>
          <dd>
            <Value text={before} />
          </dd>
          <dt>Мой вариант</dt>
          <dd>
            <Value text={local} />
          </dd>
          <dt>На сервере</dt>
          <dd>
            <Value text={server} />
          </dd>
          <dt>Итог</dt>
          <dd>
            {choice ? <Value text={choice === 'local' ? local : server} /> : 'Выберите вариант'}
          </dd>
        </dl>
        {editable && (
          <select
            aria-label={'Вариант · ' + label}
            value={choice}
            disabled={disabled || discard}
            onChange={(event) => {
              const next = new Map(choices).set(key, event.currentTarget.value);
              setChoices(next);
              onChoose?.(next);
            }}
          >
            {required && <option value="">Выберите вариант</option>}
            <option value="local">Мой вариант</option>
            <option value="server">На сервере</option>
          </select>
        )}
      </section>
    );
  });
  return (
    <>
      <p>Выберите, какие правки перенести в форму. Для записи нажмите «Сохранить» отдельно.</p>
      {rows}
      {discard && <p role="alert">Ваши правки будут потеряны. Останется версия сервера.</p>}
      <div className={styles.actions}>
        <button
          ref={cancel}
          type="button"
          onClick={() => {
            if (discard) setDiscard(false);
            else if (onCancel) onCancel();
            else setChoices(new Map());
          }}
        >
          Отмена
        </button>
        {discard ? (
          <button type="button" disabled={disabled} onClick={onDiscard}>
            Подтвердить отказ
          </button>
        ) : (
          <>
            <button
              type="button"
              disabled={disabled}
              onClick={() => {
                setDiscard(true);
                cancel.current?.focus();
              }}
            >
              Отказаться от своих правок
            </button>
            <button
              type="button"
              className={styles.primary}
              disabled={disabled || unresolved || !selected.size}
              onClick={() => onApply(selected)}
            >
              Применить перенос
            </button>
          </>
        )}
      </div>
    </>
  );
}
