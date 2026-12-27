import { Download } from 'lucide-react';
import { useLayoutEffect, useRef, useState } from 'react';
import { runDate } from '../model';
import {
  apiError,
  getRunArtifact,
  type RunArtifact,
  type RunJournalDetail,
} from '../../../shared/api';
import styles from './Artifacts.module.css';

type Refresh = (issue: ReturnType<typeof apiError>, file: RunArtifact) => void;

const uuid = /^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/i;

export function validArtifact(id: string, file: RunArtifact) {
  return (
    uuid.test(id) &&
    uuid.test(file.id) &&
    file.download_url === '/api/v1/runs/' + id + '/artifacts/' + file.id
  );
}

export function Artifacts({ run, refresh }: { run: RunJournalDetail; refresh: Refresh }) {
  if (!run.artifacts.length)
    return (
      <p>
        {'artifacts_expired' in run && run.artifacts_expired
          ? 'Срок хранения файлов истёк.'
          : 'Нет доступных файлов.'}
      </p>
    );
  return (
    <section className={styles.files}>
      <h3>Файлы</h3>
      <ul>
        {run.artifacts.map((file) => (
          <Artifact key={file.id} id={run.id} file={file} refresh={refresh} />
        ))}
      </ul>
    </section>
  );
}

function Artifact({ id, file, refresh }: { id: string; file: RunArtifact; refresh: Refresh }) {
  const active = useRef<AbortController | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ReturnType<typeof apiError>>();
  const expires = Date.parse(file.expires_at);
  const [expired, setExpired] = useState(() => Date.now() >= expires);
  const valid = validArtifact(id, file);
  const page = file.format === 'png' && /_p(\d+)\.png$/.exec(file.name)?.[1];
  useLayoutEffect(() => {
    const timer = setTimeout(() => setExpired(true), expires - Date.now());
    return () => {
      clearTimeout(timer);
      active.current?.abort();
    };
  }, [expires]);

  async function save() {
    if (!valid || active.current) return;
    if (Date.now() >= expires) return setExpired(true);
    const request = new AbortController();
    active.current = request;
    setBusy(true);
    setError(undefined);
    try {
      const result = await getRunArtifact({
        path: { id, artifact_id: file.id },
        signal: request.signal,
        cache: 'no-store',
      });
      if (request.signal.aborted) return;
      if (!(result.data instanceof Blob)) {
        const issue = apiError(result);
        setError(issue);
        if ([403, 404, 409, 410].includes(issue.status ?? 0)) refresh(issue, file);
        return;
      }
      const link = document.createElement('a');
      link.href = URL.createObjectURL(result.data);
      link.download = file.name;
      link.click();
      setTimeout(() => URL.revokeObjectURL(link.href), 1000);
    } catch (error) {
      if (!request.signal.aborted) setError(apiError({ error }));
    } finally {
      active.current = null;
      if (!request.signal.aborted) setBusy(false);
    }
  }

  return (
    <li>
      <div className={styles.file}>
        <div>
          <strong>{file.name}</strong>
          <p>
            Выход <code>{file.export_node}</code> · {file.format.toUpperCase()}
            {page && ' · страница ' + Number(page)} · {file.size_bytes.toLocaleString('ru-RU')} байт
          </p>
        </div>
        <span>До {runDate(file.expires_at)}</span>
        {expired ? (
          <span>Срок хранения истёк</span>
        ) : !valid ? (
          <span>Ссылка недоступна</span>
        ) : (
          error?.status !== 410 &&
          error?.status !== 404 && (
            <button
              type="button"
              aria-label={'Скачать ' + file.name + ' · выход ' + file.export_node}
              disabled={busy}
              onClick={() => void save()}
            >
              <Download size={15} aria-hidden />
              {busy ? 'Скачиваем…' : 'Скачать'}
            </button>
          )
        )}
      </div>
      {error && error.status !== 404 && <p role="alert">{error.message}</p>}
    </li>
  );
}
