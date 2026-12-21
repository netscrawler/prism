import { useQuery } from '@tanstack/react-query';
import { useLayoutEffect, useState } from 'react';
import { Artifacts, runReason, RunStatus, useRun, validArtifact } from '../../../entities/run';
import { useSession, useSessionState } from '../../../entities/session';
import {
  getRunArtifact,
  readError,
  type RunArtifact,
  type RunFullDetail,
} from '../../../shared/api';
import { RequestId } from '../../../shared/ui/RequestId';
import { PreviewFrame } from './PreviewFrame';
import styles from './DraftTest.module.css';

export function TestResult({ id, reportId }: { id: string; reportId?: string }) {
  const me = useSession();
  const { version } = useSessionState();
  const { data, error, refetch, isFetchedAfterMount } = useRun(id, true, version, 'draft-test');
  const failure = data?.unavailable ?? error;
  if (failure)
    return (
      <div role="alert">
        {failure.message}
        {'requestId' in failure && typeof failure.requestId === 'string' && (
          <RequestId requestId={failure.requestId} />
        )}
        {!data?.unavailable && <button onClick={() => void refetch()}>Повторить чтение</button>}
      </div>
    );
  const run = data?.run;
  if (!run || !isFetchedAfterMount) return <p role="status">Читаем состояние…</p>;
  if (
    !('type' in run) ||
    run.type !== 'test' ||
    run.mode !== 'test' ||
    run.actor_id !== me.id ||
    (run.report_id ?? undefined) !== reportId
  )
    return <p role="alert">Результат недоступен.</p>;
  return (
    <>
      <span role="status">
        <RunStatus state={run.state} />
      </span>
      {run.error && (
        <div role="alert">
          {runReason(run.error.code)}{' '}
          {run.error.request_id && <RequestId requestId={run.error.request_id} />}
        </div>
      )}
      {run.nodes
        .filter((n) => n.state === 'failed')
        .map((n) => (
          <p key={n.node_id} role="alert">
            <code>{n.node_id}</code> · Ошибка · {runReason(n.code ?? 'run_failed')}
          </p>
        ))}
      {(run.state === 'partial' || run.state === 'succeeded') && (
        <Files run={run} refresh={() => void refetch()} />
      )}
    </>
  );
}

function Files({ run, refresh }: { run: RunFullDetail; refresh: () => void }) {
  const [selected, select] = useState('');
  const [files, showFiles] = useState(false);
  const [failure, setFailure] = useState('');
  const [unavailable, setUnavailable] = useState<Record<string, string>>({});
  const artifacts = run.artifacts.filter((a) => !unavailable[a.id]);
  const views = artifacts.filter((a) => a.format === 'html' && validArtifact(run.id, a));
  const file = views.find((a) => a.id === selected) ?? views[0];
  if (failure) return <p role="alert">{failure}</p>;
  if (!run.artifacts.length) return <p role="alert">Файлы недоступны или срок хранения истёк.</p>;
  return (
    <>
      <div className={styles.tools}>
        {views.length > 1 ? (
          <label>
            Выход{' '}
            <select value={file?.id} onChange={(event) => select(event.currentTarget.value)}>
              {views.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.export_node}
                </option>
              ))}
            </select>
          </label>
        ) : (
          file && (
            <span>
              Выход <code>{file.export_node}</code>
            </span>
          )
        )}
        <button
          disabled={!artifacts.length}
          aria-expanded={files}
          onClick={() => showFiles(!files)}
        >
          Скачать
        </button>
      </div>
      {Object.entries(unavailable).map(([id, message]) => (
        <p key={id} role="alert">
          {message}
        </p>
      ))}
      {files && artifacts.length > 0 && (
        <Artifacts
          run={{ ...run, artifacts }}
          refresh={(issue, artifact) => {
            if (issue.status === 409) refresh();
            else if (issue.status === 410)
              setUnavailable((old) => ({
                ...old,
                [artifact.id]: artifact.name + ' · ' + issue.message,
              }));
            else setFailure(issue.message);
          }}
        />
      )}
      {file ? (
        <ReportHTML
          key={file.id}
          id={run.id}
          file={file}
          deny={setFailure}
          unavailable={setUnavailable}
        />
      ) : (
        <p>Нет доступного HTML для просмотра.</p>
      )}
    </>
  );
}

function ReportHTML({
  id,
  file,
  deny,
  unavailable,
}: {
  id: string;
  file: RunArtifact;
  deny: (message: string) => void;
  unavailable: React.Dispatch<React.SetStateAction<Record<string, string>>>;
}) {
  const expires = Date.parse(file.expires_at);
  const [expired, setExpired] = useState(() => expires <= Date.now());
  useLayoutEffect(() => {
    const timer = setTimeout(() => setExpired(true), expires - Date.now());
    return () => clearTimeout(timer);
  }, [expires]);
  const { data, error, refetch, isFetchedAfterMount } = useQuery({
    queryKey: ['test-html', id, file.id],
    enabled: !expired,
    retry: false,
    gcTime: 0,
    queryFn: async ({ signal }) => {
      const result = await getRunArtifact({
        path: { id, artifact_id: file.id },
        signal,
        cache: 'no-store',
      });
      if (!result.data) throw readError(result);
      if (result.data.type.split(';')[0] !== 'text/html')
        throw new Error('Недопустимый формат результата.');
      return {
        html: await result.data.text(),
        hashes: result.response?.headers.get('X-Prism-Chart-Hashes')?.split(' '),
      };
    },
  });
  useLayoutEffect(() => {
    const status = error && 'status' in error ? error.status : undefined;
    if (error && (status === 403 || status === 404)) deny(error.message);
    else if (expired || status === 410)
      unavailable((old) => ({
        ...old,
        [file.id]: file.export_node + ' · ' + (error?.message ?? 'Срок хранения результата истёк.'),
      }));
  }, [error, expired, file, deny, unavailable]);
  if (expired || expires <= Date.now()) return null;
  if (error)
    return (
      <p role="alert">
        {error.message} <button onClick={() => void refetch()}>Повторить чтение</button>
      </p>
    );
  return data && isFetchedAfterMount ? (
    <PreviewFrame {...data} />
  ) : (
    <p role="status">Открываем отчёт…</p>
  );
}
