import { FileUp, Plus, Trash2 } from 'lucide-react';
import { useLayoutEffect, useRef, useState } from 'react';
import { flushSync } from 'react-dom';
import { importRenames, type RenamePair } from '../model/renameImport';
import { removeAction } from './listActions';
import styles from './NodeForm.module.css';

const path = '/properties/mapping';

type Props = {
  columns: string;
  properties: Record<string, unknown>;
  onChange: (key: string, value: RenamePair[]) => void;
};

export function RenamePairs({ columns, properties, onChange }: Props) {
  const pairs = (properties.mapping ?? []) as RenamePair[];
  const picker = useRef<HTMLInputElement>(null);
  const [problem, setProblem] = useState('');
  const [loading, setLoading] = useState(false);

  // Любая правка отчёта делает снимок пар и обработчик сохранения устаревшими.
  useLayoutEffect(() => {
    const input = picker.current!;
    return () => {
      input.value = '';
    };
  }, [properties]);

  async function load(input: HTMLInputElement) {
    const file = input.files?.[0];
    if (!file) return;
    setLoading(true);
    setProblem('');
    try {
      const next = await importRenames(file, pairs);
      if (input.files?.[0] === file && !input.matches(':disabled')) onChange('mapping', next);
    } catch (error) {
      if (input.files?.[0] === file)
        setProblem(error instanceof Error ? error.message : 'Не удалось прочитать файл.');
    } finally {
      input.value = '';
      setLoading(false);
    }
  }

  function add() {
    flushSync(() => onChange('mapping', [...pairs, { from: '', to: '' }]));
    document.getElementById(columns + '-' + pairs.length)?.focus();
  }

  return (
    <>
      <h3>Переименование</h3>
      {pairs.map((pair, index) => (
        <div className={styles.pair} key={index} data-error-anchor>
          {(['from', 'to'] as const).map((key) => {
            const source = key === 'from';
            const label = source ? 'Исходное имя' : 'Новое имя';
            return (
              <label key={key}>
                {index === 0 && label}
                <input
                  id={source ? columns + '-' + index : undefined}
                  required
                  name={path + '/' + index + '/' + key}
                  aria-label={label + ' ' + (index + 1)}
                  list={source ? columns : undefined}
                  value={pair[key] ?? ''}
                  onChange={(e) =>
                    onChange(
                      'mapping',
                      pairs.map((item, i) =>
                        i === index ? { ...item, [key]: e.target.value } : item,
                      ),
                    )
                  }
                />
              </label>
            );
          })}
          <button
            aria-label={'Удалить пару ' + (index + 1)}
            {...removeAction(path, index, pairs.length, () =>
              onChange(
                'mapping',
                pairs.filter((_, i) => i !== index),
              ),
            )}
          >
            <Trash2 size={14} />
          </button>
        </div>
      ))}
      {new Set(pairs.map((pair) => pair.from)).size !== pairs.length && (
        <p className={styles.error}>Исходные имена не должны повторяться.</p>
      )}
      {new Set(pairs.map((pair) => pair.to)).size !== pairs.length && (
        <p className={styles.error}>Новые имена не должны повторяться.</p>
      )}
      <button id={'add-' + path} data-field={path} onClick={add}>
        <Plus size={14} /> Добавить пару
      </button>
      <input
        hidden
        ref={picker}
        type="file"
        accept=".csv,.json,.yaml,.yml"
        onChange={(event) => void load(event.currentTarget)}
      />
      <button disabled={loading} onClick={() => picker.current?.click()}>
        <FileUp size={14} /> {loading ? 'Читаем файл…' : 'Импортировать пары'}
      </button>
      <p className={styles.help}>
        CSV, JSON или YAML до 100 КиБ. Файл останется на устройстве. Уже заданные пары сохранятся.
      </p>
      {problem && (
        <p role="alert" className={styles.error}>
          {problem}
        </p>
      )}
    </>
  );
}
