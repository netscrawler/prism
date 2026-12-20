import type { EditorDictionaries } from '../../../../shared/api';
import type { Row } from '../../model/layout/rows';
import styles from './Layout.module.css';

const descriptions: Record<string, string> = {
  html: 'Интерактивная лента',
  pdf: 'Страницы',
  png: 'Файл на страницу',
  xlsx: 'Листы отчёта и данных',
  csv: 'Файл на таблицу',
  text: 'Заголовки, текст и метрики',
};

type Props = {
  dictionaries: EditorDictionaries;
  rows: Row[];
  selected: string[];
  readOnly: boolean;
  onChange: (values: string[]) => void;
};

export function Formats({ dictionaries, rows, selected, readOnly, onChange }: Props) {
  const { export_formats, block_formats } = dictionaries;
  if (!export_formats || !block_formats) return <p role="alert">Справочник форматов недоступен.</p>;
  const blocks = rows.flatMap((row) => row.blocks);
  return (
    <section className={styles.formats} aria-label="Форматы выхода">
      <h3>Форматы выхода</h3>
      {!selected.length && <p role="alert">Выберите хотя бы один формат.</p>}
      {new Set(selected).size !== selected.length && (
        <p role="alert">Формат повторяется. Снимите отметку и выберите его один раз.</p>
      )}
      {[...new Set([...export_formats, ...selected])].map((format) => {
        const checked = selected.includes(format);
        const skipped = blocks.filter(({ type }) => !block_formats[type]?.includes(format));
        const label = format.toUpperCase();
        return (
          <div key={format}>
            <label>
              <input
                type="checkbox"
                checked={checked}
                disabled={readOnly}
                onChange={() =>
                  onChange(checked ? selected.filter((v) => v !== format) : [...selected, format])
                }
              />
              {label}
            </label>
            <span>
              {Object.hasOwn(descriptions, format) ? descriptions[format] : 'Неизвестный формат'}
            </span>
            {skipped.length === blocks.length ? (
              <span role={checked ? 'alert' : undefined}>
                {checked
                  ? label + ' — нет поддерживаемых блоков. Запись недоступна.'
                  : 'Нет поддерживаемых блоков'}
              </span>
            ) : (
              <span>
                {skipped.length ? 'Пропущены ' + skipped.map((b) => b.id).join(', ') : 'Все блоки'}
              </span>
            )}
          </div>
        );
      })}
      <p>Действия по клику работают только в HTML дашборда. В PDF остаются обычные ссылки URL.</p>
    </section>
  );
}
