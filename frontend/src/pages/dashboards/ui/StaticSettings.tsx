import { useEffect, useEffectEvent, useState } from 'react';
import type { DashboardStatic } from '../../../shared/api';

type Kind = DashboardStatic['kind'];
export const staticNames: Record<Kind, string> = {
  text: 'Текст',
  markdown: 'Markdown',
  image: 'Изображение',
  link: 'Ссылка',
  divider: 'Разделитель',
};

export function StaticSettings({
  view,
  set,
}: {
  view?: DashboardStatic;
  set: (view?: DashboardStatic) => void;
}) {
  const text = view?.kind === 'text' || view?.kind === 'markdown';
  function select(kind: Kind | '') {
    if (!kind) return set(undefined);
    if (kind === 'divider') return set({ kind });
    if (kind === 'image' || kind === 'link') return set({ kind, content: '', label: '' });
    set({ kind, content: text ? view.content : '' });
  }
  return (
    <>
      <label>
        Содержимое панели
        <select
          aria-label="Содержимое панели"
          value={view?.kind ?? ''}
          onChange={(e) => select(e.target.value as Kind | '')}
        >
          <option value="">Без статики</option>
          {Object.entries(staticNames).map(([kind, name]) => (
            <option key={kind} value={kind}>
              {name}
            </option>
          ))}
        </select>
      </label>
      {text && (
        <label>
          Текст панели
          <textarea
            required
            rows={5}
            value={view.content}
            onChange={(e) => set({ ...view, content: e.target.value })}
          />
          {view.kind === 'markdown' && <small># Заголовок, **жирный**, *курсив*</small>}
        </label>
      )}
      {view?.kind === 'image' && <ImageFile set={(content) => set({ ...view, content })} />}
      {view?.kind === 'link' && (
        <label>
          Адрес ссылки (HTTP или HTTPS)
          <input
            required
            type="url"
            value={view.content}
            onChange={(e) => set({ ...view, content: e.target.value })}
          />
        </label>
      )}
      {(view?.kind === 'image' || view?.kind === 'link') && (
        <label>
          {view.kind === 'image' ? 'Альтернативный текст' : 'Подпись ссылки'}
          <input
            required
            value={view.label}
            onChange={(e) => set({ ...view, label: e.target.value })}
          />
        </label>
      )}
    </>
  );
}

function ImageFile({ set }: { set: (content: string) => void }) {
  const [file, choose] = useState<File>();
  const [error, fail] = useState('');
  const loaded = useEffectEvent(set);
  useEffect(() => {
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => loaded(String(reader.result));
    reader.onerror = () => fail('Не удалось прочитать файл.');
    reader.readAsDataURL(file);
    return () => reader.abort();
  }, [file]);
  return (
    <label>
      PNG до 1 МиБ, до 2048 × 2048
      <input
        type="file"
        accept="image/png"
        onChange={(e) => {
          const next = e.target.files?.[0];
          const invalid = next && (next.type !== 'image/png' || next.size > 1024 * 1024);
          fail(invalid ? 'Выберите PNG до 1 МиБ.' : '');
          choose(invalid ? undefined : next);
        }}
      />
      {error && <span role="alert">{error}</span>}
    </label>
  );
}
