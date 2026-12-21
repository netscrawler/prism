import { useLayoutEffect, useMemo, useRef } from 'react';
import { changes, inspect, type Draft } from '../../../entities/report-draft';
import { useSessionState } from '../../../entities/session';
import { RequestId } from '../../../shared/ui/RequestId';
import { incompatible, type ReportValues } from '../model/components';
import { outputs } from '../model/save';
import { useGraphContracts } from '../model/useGraphContracts';
import type { Schema } from '../model/schema';
import { validFields } from './layout/fields';
import { Formats } from './layout/Formats';
import dialogStyles from '../../../shared/ui/ReportReview.module.css';
import styles from './Editor.module.css';

type Props = {
  draft: Draft;
  comment: string;
  onComment: (text: string) => void;
  onCancel: () => void;
  onSave: () => void;
};

export function Save({ draft: { base, text }, comment, onComment, onCancel, onSave }: Props) {
  const dialog = useRef<HTMLDialogElement>(null);
  const cancel = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => {
    const element = dialog.current!;
    element.showModal();
    cancel.current?.focus();
    return () => element.close();
  }, []);
  const { version } = useSessionState();
  const { data, error, refetch } = useGraphContracts(version);
  const model = useMemo(() => {
    if (!data) return;
    const report: ReportValues & { active?: boolean; recipients?: string[]; crons?: string[] } =
      JSON.parse(text);
    const warning = incompatible(report, data.schema, data.catalog);
    if (warning) return warning;
    if (!base.id && report.active)
      return 'Новый отчёт создаётся выключенным. Снимите отметку «Активен».';
    if (base.id && report.name !== inspect(base.text).name)
      return 'Имя созданного отчёта менять нельзя.';
    try {
      const sinks = outputs(text, report.nodes ?? [], data.dictionaries.block_formats);
      if (!sinks.length) return 'Для записи нужен хотя бы один выход snk.report.';
      const schema = data.catalog.find((item) => item.name === 'snk.report')
        ?.properties_schema as Schema;
      for (const sink of sinks) {
        const invalid = sink.rows
          .flatMap((row) => row.blocks)
          .find((block) => !validFields(block, schema.$defs ?? {}));
        if (invalid) return 'Проверьте поля блока «' + invalid.id + '» в выходе «' + sink.id + '».';
      }
      const active = inspect(base.text).active;
      return {
        report,
        sinks,
        active,
        diff: active || report.active ? changes(base.text, text) : [],
      };
    } catch (e) {
      return e instanceof Error ? e.message : 'Проверьте макет в JSON.';
    }
  }, [base, text, data]);
  const ready = typeof model === 'object' ? model : undefined;
  const tooLong = Array.from(comment).length > 1000;
  return (
    <dialog
      className={dialogStyles.save}
      ref={dialog}
      onCancel={onCancel}
      aria-labelledby="save-report"
    >
      <h3 id="save-report">Сохранить отчёт?</h3>
      <div className={dialogStyles.review + ' ' + styles.review}>
        {error ? (
          <div role="alert">
            {error.message}{' '}
            {'requestId' in error && typeof error.requestId === 'string' && (
              <RequestId requestId={error.requestId} />
            )}{' '}
            <button onClick={() => void refetch()}>Повторить</button>
          </div>
        ) : typeof model === 'string' ? (
          <p className={styles.error} role="alert">
            {model}
          </p>
        ) : ready && data ? (
          <>
            <p>
              {ready.report.name} ·{' '}
              {!base.id
                ? 'Выключен · Доступ закрыт'
                : ready.report.active
                  ? 'Будет включён'
                  : 'Будет выключен'}
            </p>
            {(ready.active || ready.report.active) && (
              <>
                <p>
                  Изменения повлияют на следующие запуски. У уже принятых заданий свой снимок
                  отчёта, права проверяются повторно.
                </p>
                <p>
                  Получатели — {ready.report.recipients?.join(', ') || 'нет'}
                  <br />
                  Расписания — {ready.report.crons?.join(', ') || 'нет'}
                </p>
                <table>
                  <caption>Изменения относительно версии {base.version}</caption>
                  <thead>
                    <tr>
                      <th>Поле</th>
                      <th>Было</th>
                      <th>Станет</th>
                    </tr>
                  </thead>
                  <tbody>
                    {ready.diff.map(({ key, before, after }) => (
                      <tr key={key}>
                        <th>{key}</th>
                        <td>
                          <code>{before ?? 'Нет поля'}</code>
                        </td>
                        <td>
                          <code>{after ?? 'Нет поля'}</code>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </>
            )}
            {ready.sinks.map(({ id, formats, rows }, i) => (
              <div key={i}>
                <strong>Выход {id}</strong>
                <Formats
                  dictionaries={data.dictionaries}
                  rows={rows}
                  selected={formats}
                  readOnly
                  onChange={() => {}}
                />
              </div>
            ))}
          </>
        ) : (
          <p role="status">Проверяем совместимость…</p>
        )}
        <label>
          Комментарий
          <input
            value={comment}
            onChange={(event) => onComment(event.target.value)}
            placeholder="Необязательно"
          />
        </label>
        {tooLong && (
          <p role="alert" className={styles.error}>
            Максимум 1000 символов.
          </p>
        )}
      </div>
      <div className={dialogStyles.actions}>
        <button ref={cancel} onClick={onCancel}>
          Отмена
        </button>
        <button
          className={dialogStyles.primary}
          disabled={!ready || !!error || ready.sinks.some((s) => s.blocked) || tooLong}
          onClick={onSave}
        >
          Сохранить версию
        </button>
      </div>
    </dialog>
  );
}
