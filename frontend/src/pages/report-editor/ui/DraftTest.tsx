import { useQueryClient } from '@tanstack/react-query';
import { useLayoutEffect, useRef, useState } from 'react';
import { Link, useLocation } from 'react-router';
import { useDraft, reportHeaders, type Draft } from '../../../entities/report-draft';
import { useSession, useSessionState } from '../../../entities/session';
import { Parameters, type ParameterDraft } from '../../../features/report-parameters';
import { createSubmission, useRetryExpired } from '../../../features/submit-run';
import type { readError } from '../../../shared/api';
import dialogStyles from '../../../shared/ui/ReportReview.module.css';
import { RunIssues } from './RunIssues';
import { parameters } from '../model/parameters';
import { TestResult } from './TestResult';
import styles from './DraftTest.module.css';

type Failure = ReturnType<typeof readError> & { canRetry?: boolean };
function snapshot({ base, text }: Draft) {
  const form = parameters(text).previewInputs();
  const { nodes, title }: { nodes: unknown; title: unknown } = JSON.parse(text);
  const outputs = !Array.isArray(nodes)
    ? []
    : nodes.flatMap((n) => {
        if (n?.component !== 'snk.report' || typeof n.id !== 'string') return [];
        const { title: name, formats } = n.properties ?? {};
        const label = typeof name === 'string' && name ? name : title;
        return [
          {
            id: n.id,
            title: typeof label === 'string' ? label : '',
            formats: Array.isArray(formats)
              ? formats.filter((f) => typeof f === 'string').join(', ')
              : '',
          },
        ];
      });
  const needsInput = outputs.length > 1 || !!form?.presets || !!form?.fields.length;
  return { base, text, form, outputs, needsInput };
}
type Snapshot = ReturnType<typeof snapshot>;
type TestView = {
  key: string;
  test: Snapshot;
  selected: string[];
  values?: ParameterDraft;
  id: string;
};

export function DraftTest({ draft, disabled }: { draft: Draft; disabled: boolean }) {
  const me = useSession();
  const { reload } = useDraft();
  const { version, state } = useSessionState();
  const { key } = useLocation();
  const client = useQueryClient();
  const receipt = ['unconfirmed-run', version, draft.base.id, 'draft-test'];
  const dialog = useRef<HTMLDialogElement>(null);
  // Проверка сеанса размонтирует редактор. Возвращаем только ввод и ID, результат читаем заново.
  const [restored] = useState(() => {
    const view = client.getQueryData<TestView>(['draft-test', version]);
    if (
      disabled ||
      !view ||
      view.key !== key ||
      view.test.base !== draft.base ||
      view.test.text !== draft.text
    )
      return;
    const failure = state.failure?.path;
    if (failure?.startsWith('/api/v1/runs/' + view.id)) return;
    return view;
  });
  const [test, setTest] = useState(restored?.test);
  const [values, remember] = useState(restored?.values);
  const [input, setInput] = useState<string | null>(null);
  const [sent, setSent] = useState<string>();
  const [selected, select] = useState(restored?.selected ?? []);
  const [id, setId] = useState(restored?.id ?? '');
  const [error, setError] = useState<Failure>();
  const expired = useRetryExpired(error);
  const [busy, setBusy] = useState(false);
  const [unknown, setUnknown] = useState(() => !!client.getQueryData(receipt));
  const request = useRef<{
    controller: AbortController;
    submission: ReturnType<typeof createSubmission>;
  } | null>(null);

  useLayoutEffect(() => {
    const queryKey = ['draft-test', version];
    if (test) client.setQueryData<TestView>(queryKey, { test, key, id, selected, values });
    else client.removeQueries({ queryKey, exact: true });
  }, [client, version, test, key, id, selected, values]);

  useLayoutEffect(() => {
    const element = dialog.current;
    if (!element) return;
    element.showModal();
    return () => {
      request.current?.controller.abort();
      element.close();
    };
  }, [test]);

  useLayoutEffect(() => {
    if (test && draft.base !== test.base) close();
  }, [test, draft.base]);

  async function send(start?: Snapshot, values = '{"params":{}}', nodes?: string[]) {
    if (start) {
      setSent(values);
      const controller = new AbortController();
      request.current = { controller, submission: createSubmission(controller.signal) };
    }
    if (!request.current) return;
    const {
      controller: { signal },
      submission,
    } = request.current;
    setBusy(true);
    setError(undefined);
    client.setQueryData(receipt, true);
    try {
      let accepted;
      if (start) {
        const { base, text } = start;
        const reference = base.id
          ? `"report_id":${JSON.stringify(base.id)},"report_revision":${base.revision},`
          : '';
        const outputs =
          nodes && nodes.length !== start.outputs.length
            ? `"export_nodes":${JSON.stringify(nodes)},`
            : '';
        // Точные лексемы DSL, revision и параметров могут выходить за диапазон Number.
        accepted = await submission.start({
          headers: reportHeaders(base.id, draft.connectionDraft),
          json: `{"mode":"test",${reference}${outputs}"dsl":${text},${values.slice(1)}`,
        });
      } else accepted = await submission.retry();
      if (signal.aborted) return;
      client.removeQueries({ queryKey: receipt, exact: true });
      setId(accepted.run_id);
    } catch (cause) {
      if (signal.aborted) return;
      const failure = cause as Failure;
      if (start && !unknown && failure.status && failure.status >= 400 && failure.status < 500)
        client.removeQueries({ queryKey: receipt, exact: true });
      if (draft.base.id && (failure.status === 403 || failure.status === 404)) reload();
      setError(failure);
    } finally {
      if (!signal.aborted) setBusy(false);
    }
  }

  function open() {
    const next = snapshot(draft);
    const previous = !!client.getQueryData(receipt);
    setUnknown(previous);
    setTest(next);
    select(next.outputs.map((output) => output.id));
    setInput(null);
    remember(undefined);
    setError(undefined);
    setId('');

    if (next.form && !next.needsInput && !previous) void send(next);
  }
  function close() {
    request.current?.controller.abort();
    request.current = null;
    dialog.current?.close();
    setTest(undefined);
    setBusy(false);
    setId('');
  }
  const form = test?.form;
  const showForm = form && !id && (test.needsInput || unknown || test === restored?.test);
  const configuring = showForm && !busy && error?.canRetry === undefined;
  return (
    <>
      <button disabled={disabled} onClick={open}>
        Тестовый запуск
      </button>
      {test && (
        <dialog
          ref={dialog}
          className={dialogStyles.save + ' ' + styles.test}
          aria-labelledby="test-title"
          onCancel={(event) => {
            event.preventDefault();
            close();
          }}
        >
          <h3 id="test-title">Тестовый запуск · Черновик</h3>
          <div className={dialogStyles.review}>
            {!form && <p role="alert">Исправьте описание параметров в свойствах отчёта.</p>}
            {configuring && unknown && (
              <p role="alert">
                Результат предыдущей отправки неизвестен. Сначала проверьте{' '}
                <Link to="/runs">журнал</Link>.
              </p>
            )}
            {showForm && (
              <div hidden={!configuring}>
                <Parameters
                  {...form}
                  zone={me.report_timezone}
                  onSnapshot={setInput}
                  initial={values}
                  remember={remember}
                  errors={error?.fields}
                  errorsFor={sent}
                />
                {test.outputs.length > 1 && (
                  <fieldset className={styles.outputs}>
                    <legend>Выходы</legend>
                    {test.outputs.map(({ id: node, title, formats }, i) => (
                      <label key={i}>
                        <input
                          type="checkbox"
                          checked={selected.includes(node)}
                          onChange={(e) =>
                            select(
                              e.currentTarget.checked
                                ? [...selected, node]
                                : selected.filter((n) => n !== node),
                            )
                          }
                        />
                        {[title, node, formats].filter(Boolean).join(' · ')}
                      </label>
                    ))}
                  </fieldset>
                )}
              </div>
            )}
            {busy && <p role="status">Отправляем черновик…</p>}
            {error && (
              <div role="alert">
                {expired ? (
                  'Срок проверки истёк.'
                ) : (
                  <RunIssues form={form} text={test.text} error={error} />
                )}{' '}
                {(error.canRetry !== undefined || error.status === 409) && (
                  <Link to="/runs">Открыть журнал</Link>
                )}
              </div>
            )}
            {id && <TestResult id={id} reportId={test.base.id} />}
          </div>
          <div className={dialogStyles.actions}>
            <button onClick={close}>К редактору</button>
            {busy ? (
              <button disabled>Отправляем…</button>
            ) : error?.canRetry && !expired ? (
              <button className={dialogStyles.primary} onClick={() => void send()}>
                Проверить исходный запрос
              </button>
            ) : (
              configuring && (
                <button
                  className={dialogStyles.primary}
                  disabled={
                    !input || (!selected.length && test.outputs.length > 0) || error?.status === 409
                  }
                  onClick={() => input && void send(test, input, selected)}
                >
                  Запустить тест
                </button>
              )
            )}
          </div>
        </dialog>
      )}
    </>
  );
}
