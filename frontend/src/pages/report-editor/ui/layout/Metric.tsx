import { ColumnField } from './ColumnField';
import { useState } from 'react';
import { Confirm } from '../../../../shared/ui/Confirm';
import { Format } from './Format';
import type { BlockProps } from './fields';

export function Metric(props: BlockProps) {
  const { block, set, tables, defs } = props;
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
      <ColumnField editor={props} label="Поле метрики" path={['field']} value={block.field} />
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
        <ColumnField
          editor={props}
          label="Поле сравнения"
          path={['compare']}
          value={block.compare}
          optional
          placeholder="Число из той же строки"
        />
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
            aria-invalid={!!unavailable}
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
            {(['x', 'y'] as const).map((axis) => (
              <ColumnField
                key={axis}
                editor={props}
                label={'Поле ' + axis.toUpperCase()}
                path={['spark', axis]}
                table={unavailable ? '' : spark.table}
                value={spark[axis]}
                placeholder={axis === 'y' ? 'Числовое поле' : undefined}
              />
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
