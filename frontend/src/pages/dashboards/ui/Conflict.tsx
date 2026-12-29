import { useState } from 'react';
import { reviewReport } from '../../../entities/report-draft';
import { type DashboardDraft } from '../../../shared/api';
import styles from '../../../shared/ui/Resource.module.css';
import { type loadDraft } from '../api/draft';
import { serializeLayout } from '../model/serialize';

type Snapshot = Awaited<ReturnType<typeof loadDraft>>;

export function Conflict({
  base,
  original,
  doc,
  fresh,
  transfer,
}: {
  base: Snapshot;
  original: string;
  doc: DashboardDraft;
  fresh: Snapshot;
  transfer: (raw: string) => void;
}) {
  const [selected, setSelected] = useState(new Set<string>());
  const diff = reviewReport(base.raw, serializeLayout(doc, original), fresh.raw);
  const choices = diff.fields.filter(
    (field) => field.local !== field.before && field.local !== field.server,
  );
  const keys = new Set(choices.filter((f) => selected.has(f.key)).map((f) => f.key));
  const raw = diff.merge(keys);
  const merged: DashboardDraft = JSON.parse(raw);
  const { items = [], tabs = [], panels } = merged.definition;
  const placements = new Set(panels.map((p) => p.id));
  const valid =
    [...items, ...tabs.flatMap((t) => t.items ?? [])]
      .flatMap((item) => item.group?.panels ?? [item.panel!])
      .every((id) => placements.delete(id)) && !placements.size;
  return (
    <div className={styles.conflict}>
      <p>Выберите свои правки для переноса. Остальные поля будут взяты с сервера.</p>
      <table className={styles.list} aria-label="Сверка черновика">
        <thead>
          <tr>
            <th>Поле</th>
            <th>Было</th>
            <th>Ваш ввод</th>
            <th>На сервере</th>
          </tr>
        </thead>
        <tbody>
          {diff.fields.map((field) => (
            <tr key={field.key}>
              <th scope="row">
                {choices.includes(field) && (
                  <input
                    type="checkbox"
                    aria-label={'Перенести ' + field.label}
                    checked={keys.has(field.key)}
                    onChange={(event) => {
                      if (event.target.checked) keys.add(field.key);
                      else keys.delete(field.key);
                      setSelected(keys);
                    }}
                  />
                )}
                {field.label}
              </th>
              {[field.before, field.local, field.server].map((value, index) => (
                <td key={index}>{changeValue(field.label, value)}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
      {!valid && (
        <p role="alert">
          Выберите панели вместе с их размещением. Каждая панель должна встретиться ровно один раз.
        </p>
      )}
      {choices.some((field) => field.label === 'definition.panels') && (
        <p>Перенос списка панелей заменит и их локальные настройки данных.</p>
      )}
      <button disabled={!keys.size || !valid} onClick={() => transfer(raw)}>
        Перенести выбранное
      </button>
    </div>
  );
}

export function changeValue(label: string, value?: string) {
  if (value === undefined) return 'Нет';
  if (label === 'definition.panels') return value.split('\n')[0];
  if (/(^|\.)(nodes|variables|source)(\.|\[|$)/.test(label)) return 'Настройки данных';
  return value;
}
