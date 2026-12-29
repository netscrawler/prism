import { applyEdits, modify } from 'jsonc-parser';
import { parameterTypes } from '../../../features/report-parameters';
import type { DatasetColumn, DatasetOutput } from '../../../shared/api';
import type { GraphNode } from '../model/graph';
import { removeAction } from './listActions';
import { RowActions } from './RowActions';
import styles from './Editor.module.css';
import fields from './NodeForm.module.css';

type Props = {
  text: string;
  nodes: GraphNode[];
  onCommit: (text: string) => void;
};

const types = { ...parameterTypes, duration: 'Длительность' };

export function DatasetOutputs({ text, nodes, onCommit }: Props) {
  const outputs: DatasetOutput[] = JSON.parse(text).outputs ?? [];
  const tables = nodes.flatMap(({ id, tables }) => tables.map((table) => ({ node: id, table })));
  const selected = new Set(outputs.map((output) => output.table));
  const free = tables.find(({ table }) => !selected.has(table));

  function save(next: DatasetOutput[]) {
    onCommit(applyEdits(text, modify(text, ['outputs'], next, {})));
  }

  return (
    <div className={styles.form}>
      <div className={styles.settings}>
        <h3>Выходные таблицы</h3>
        {!tables.length && <p>Добавьте на схему узел с выходной таблицей.</p>}
        {outputs.map((output, i) => {
          const columns = output.columns ?? [];
          const path = 'dataset-columns-' + i;
          const current = tables.findIndex(
            ({ node, table }) => node === output.node && table === output.table,
          );
          function update(patch: Partial<DatasetOutput>) {
            save(outputs.map((item, index) => (index === i ? { ...item, ...patch } : item)));
          }
          function change(index: number, patch: Partial<DatasetColumn>) {
            update({
              columns: columns.map((column, j) => (index === j ? { ...column, ...patch } : column)),
            });
          }

          return (
            <section key={i} aria-label={'Выход ' + (i + 1)}>
              <div className={fields.operand}>
                <label>
                  Узел и таблица {i + 1}
                  <select value={current} onChange={(e) => update(tables[Number(e.target.value)]!)}>
                    {current < 0 && (
                      <option disabled value={-1}>
                        {output.node} · {output.table} (нет на схеме)
                      </option>
                    )}
                    {tables.map(({ node, table }, index) => (
                      <option
                        key={index}
                        value={index}
                        disabled={table !== output.table && selected.has(table)}
                      >
                        {node} · {table}
                      </option>
                    ))}
                  </select>
                </label>
                <button
                  {...removeAction('dataset-outputs', i, outputs.length, () =>
                    save(outputs.filter((_, j) => i !== j)),
                  )}
                >
                  Удалить выход {i + 1}
                </button>
              </div>
              {!columns.length && <p>Для публикации укажите колонки таблицы в порядке выдачи.</p>}
              {columns.map((column, j) => (
                <div className={fields.pair} key={j}>
                  <label>
                    Имя колонки
                    <input
                      required
                      value={column.name}
                      onChange={(e) => change(j, { name: e.target.value })}
                    />
                  </label>
                  <label>
                    Тип колонки
                    <select
                      value={column.type}
                      onChange={(e) => change(j, { type: e.target.value as DatasetColumn['type'] })}
                    >
                      {Object.entries(types).map(([type, label]) => (
                        <option key={type} value={type}>
                          {label}
                        </option>
                      ))}
                    </select>
                  </label>
                  <RowActions
                    path={path}
                    index={j}
                    label={'колонку ' + (j + 1)}
                    items={columns}
                    onChange={(columns) => update({ columns })}
                  />
                </div>
              ))}
              <button
                id={'add-' + path}
                onClick={() => update({ columns: [...columns, { name: '', type: 'string' }] })}
              >
                Добавить колонку
              </button>
            </section>
          );
        })}
        <section>
          <button
            id="add-dataset-outputs"
            disabled={!free}
            onClick={() => free && save([...outputs, free])}
          >
            Добавить выход
          </button>
        </section>
      </div>
    </div>
  );
}
