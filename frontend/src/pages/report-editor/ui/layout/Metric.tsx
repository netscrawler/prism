import { useState } from 'react';
import { Confirm } from '../../../../shared/ui/Confirm';
import { Format } from './Format';
import type { BlockProps } from './fields';

export function Metric(props: BlockProps) {
  const { block, set, tables, fieldsByTable, defs } = props;
  const [remove, setRemove] = useState(false);
  const spark = block.spark as { table: string; x: string; y: string } | undefined;
  const sources = tables.filter((table) => table !== block.table);
  const unavailable = spark && !sources.includes(spark.table);
  const metric = defs.block?.oneOf?.find((item) => item.then?.properties?.type?.const === 'metric')
    ?.then?.properties;

  function choose(table: string) {
    if (!table) setRemove(true);
    else if (spark) set(['spark', 'table'], table);
    else set(['spark'], { table, x: '', y: '' });
  }
  return (
    <>
      <label>
        Поле метрики
        <input
          required
          list="block-fields"
          name="field"
          value={String(block.field ?? '')}
          onChange={(e) => set(['field'], e.target.value, true)}
        />
      </label>
      <p>
        Метрика требует ровно одну строку. Пустая таблица или несколько строк вызовут ошибку при
        построении отчёта.
      </p>
      <label>
        Подпись метрики
        <input
          name="label"
          value={String(block.label ?? '')}
          onChange={(e) => set(['label'], e.target.value || undefined, true)}
        />
      </label>
      <Format {...props} value={block} path={[]} />
      <fieldset>
        <legend>Сравнение</legend>
        <label>
          Поле сравнения
          <input
            list="block-fields"
            placeholder="Число из той же строки"
            name="compare"
            value={String(block.compare ?? '')}
            onChange={(e) => set(['compare'], e.target.value || undefined, true)}
          />
        </label>
        <label>
          Хорошее направление
          <select
            name="good"
            value={String(block.good ?? '')}
            onChange={(e) => set(['good'], e.target.value || undefined)}
          >
            <option value="">Без выделения цветом</option>
            {metric?.good?.enum?.map((direction) => (
              <option key={direction} value={direction}>
                {direction === 'up' ? 'Рост' : 'Снижение'}
              </option>
            ))}
          </select>
        </label>
      </fieldset>
      <fieldset>
        <legend>Мини-график</legend>
        <label>
          Таблица мини-графика
          <select
            name="spark/table"
            value={spark?.table ?? ''}
            onChange={(e) => choose(e.target.value)}
          >
            <option value="">Без мини-графика</option>
            {unavailable && (
              <option disabled value={spark.table}>
                {spark.table}
              </option>
            )}
            {sources.map((table) => (
              <option key={table} value={table}>
                {table}
              </option>
            ))}
          </select>
        </label>
        {unavailable && (
          <p role="alert">
            Блок {String(block.id)}. Таблица «{spark.table}» недоступна для мини-графика.
          </p>
        )}
        {!sources.length && <p>Подключите ещё одну входную таблицу для мини-графика.</p>}
        {spark && (
          <>
            <datalist id="spark-fields">
              {fieldsByTable.get(spark.table)?.map((field) => (
                <option key={field} value={field} />
              ))}
            </datalist>
            {(['x', 'y'] as const).map((axis) => (
              <label key={axis}>
                Поле {axis.toUpperCase()}
                <input
                  required
                  list="spark-fields"
                  name={'spark/' + axis}
                  value={spark[axis] ?? ''}
                  placeholder={axis === 'y' ? 'Числовое поле' : undefined}
                  onChange={(e) => set(['spark', axis], e.target.value, true)}
                />
              </label>
            ))}
            {remove && (
              <Confirm
                title="Убрать мини-график?"
                action="Убрать"
                onCancel={() => setRemove(false)}
                onConfirm={() => {
                  setRemove(false);
                  set(['spark'], undefined);
                }}
              >
                Будут удалены привязки таблицы и полей X и Y.
              </Confirm>
            )}
          </>
        )}
      </fieldset>
    </>
  );
}
