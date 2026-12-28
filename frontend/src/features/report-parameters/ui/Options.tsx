import { useLayoutEffect, useRef, useState } from 'react';
import { ListFilter } from 'lucide-react';
import { loadOptions } from '../../../entities/report';

export function Options({
  id,
  name,
  title,
  manual,
  select,
  onUnavailable,
}: {
  id: string;
  name: string;
  title: string;
  manual: string;
  onUnavailable?: (error: Error & { requestId?: string }) => void;
  select: (value: string) => void;
}) {
  const empty = useRef<HTMLElement>(null);
  const active = useRef<AbortController | null>(null);
  const [list, setList] = useState<{
    values: Awaited<ReturnType<typeof loadOptions>>;
    focus: boolean;
  }>();
  const [error, setError] = useState<{
    message: string;
    requestId?: string;
    status?: number;
    code?: string;
  }>();
  const [busy, setBusy] = useState(false);
  useLayoutEffect(() => () => active.current?.abort(), []);
  useLayoutEffect(() => {
    if (list?.focus) empty.current?.focus();
  }, [list]);
  async function open(event: React.MouseEvent<HTMLButtonElement>) {
    if (busy) return;
    const button = event.currentTarget;
    const controller = new AbortController();
    active.current = controller;
    setBusy(true);
    setError(undefined);
    try {
      const result = await loadOptions(id, name, controller.signal);
      if (!controller.signal.aborted)
        setList({ values: result, focus: document.activeElement === button });
    } catch (e) {
      if (controller.signal.aborted) return;
      if (
        e instanceof Error &&
        onUnavailable &&
        (('status' in e && e.status === 404) || ('code' in e && e.code === 'view_revision_changed'))
      ) {
        onUnavailable(e);
        return;
      }
      setError(e instanceof Error ? e : { message: 'Не удалось получить варианты.' });
    } finally {
      if (!controller.signal.aborted) setBusy(false);
    }
  }
  if (list) {
    const { values, focus } = list;
    return (
      <>
        {values.length ? (
          <label>
            Выбор · {title}
            <select autoFocus={focus} value="" onChange={(event) => select(event.target.value)}>
              <option value="" disabled>
                Выберите из списка
              </option>
              {values.map((v, i) => (
                <option value={String(v)} key={i}>
                  {typeof v === 'boolean' ? (v ? 'Да' : 'Нет') : String(v)}
                </option>
              ))}
            </select>
          </label>
        ) : (
          <small tabIndex={-1} ref={empty} role="status">
            Вариантов нет. {manual}
          </small>
        )}
        {values.length >= 1000 && (
          <small role="status">Показано до 1000 вариантов. Можно ввести другое значение.</small>
        )}
        <small>Остальные параметры взяты по умолчанию.</small>
      </>
    );
  }
  const label = error ? 'Обновить варианты' : 'Варианты';
  const denied = [401, 403, 404].includes(error?.status ?? 0);
  return (
    <>
      {error && (
        <small role="alert">
          Варианты для «{title}» недоступны.{' '}
          {error.code !== 'invalid_options_column' && error.message} {!denied && manual}
        </small>
      )}
      {!denied && (
        <button
          type="button"
          aria-disabled={busy}
          aria-busy={busy}
          onClick={open}
          aria-label={label + ' · ' + title}
        >
          <ListFilter aria-hidden size={15} />
          {busy ? 'Загружаем…' : label}
        </button>
      )}
    </>
  );
}
