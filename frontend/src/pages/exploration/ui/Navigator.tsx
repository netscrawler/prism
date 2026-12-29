import { ChevronRight, RefreshCw, Star } from 'lucide-react';
import { useMemo, useState } from 'react';
import {
  getExplorationCatalog,
  readError,
  type GetExplorationCatalogResponse,
} from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { bySchema, objectKey, selectSQL, type Relation } from '../model/catalog';
import type { selection } from '../model/tabs';
import css from './Navigator.module.css';

type Props = {
  account: string;
  input: ReturnType<typeof selection>;
  choose: (fields: { schema: string; table: string }) => void;
};

const kinds = {
  table: 'Таблица',
  view: 'Представление',
  materialized_view: 'Материализованное представление',
};

export function Navigator(props: Props) {
  const { connection } = props.input;
  const { data, error, isFetching, refetch } = useSourceQuery(
    ['exploration', props.account, 'catalog', connection],
    false,
    async (signal) => {
      const result = await getExplorationCatalog({ query: { connection }, signal });
      if (!result.data) throw readError(result);
      return result.data;
    },
  );
  return (
    <div className={css.navigator}>
      {error && !isFetching && <p role="alert">Не удалось загрузить каталог.</p>}
      <button disabled={isFetching} onClick={() => void refetch()}>
        <RefreshCw size={14} aria-hidden />
        {error ? 'Повторить' : data ? 'Обновить каталог' : 'Открыть каталог'}
      </button>
      {isFetching ? (
        <p role="status">Загружаем каталог…</p>
      ) : (
        !error && data && <Tree {...props} catalog={data} />
      )}
    </div>
  );
}

function readList(key: string) {
  try {
    const list: unknown = JSON.parse(localStorage.getItem(key) ?? '[]');
    if (Array.isArray(list) && list.every((item) => typeof item === 'string'))
      return list as string[];
  } catch {
    // Без доступа к хранилищу списки работают до обновления каталога.
  }
  return [];
}

function Tree({
  account,
  input,
  choose,
  catalog,
}: Props & { catalog: GetExplorationCatalogResponse }) {
  const key = 'prism.catalog.' + JSON.stringify([account, input.connection, catalog.database]);
  const [lists, setLists] = useState(() => ({
    favorites: readList(key + '.favorites'),
    recent: readList(key + '.recent'),
  }));
  const [selection, setSelection] = useState<{ item: Relation; names: string[] }>();
  if (selection && (selection.item.schema !== input.schema || selection.item.name !== input.table))
    setSelection(undefined);
  const [warning, setWarning] = useState(false);
  const [search, setSearch] = useState('');
  const [filter, setFilter] = useState('');
  const keys =
    filter === 'favorites' ? lists.favorites : filter === 'recent' ? lists.recent : undefined;
  const groups = useMemo(() => bySchema(catalog.objects, search, keys), [catalog, search, keys]);
  function save(list: keyof typeof lists, id: string) {
    const rest = lists[list].filter((value) => value !== id);
    const remove = list === 'favorites' && lists.favorites.includes(id);
    const next = remove ? rest : [id, ...rest];
    if (list === 'recent') next.splice(20);
    setLists({ ...lists, [list]: next });
    try {
      localStorage.setItem(key + '.' + list, JSON.stringify(next));
    } catch {
      setWarning(true);
    }
  }

  return (
    <>
      <h3>{catalog.database}</h3>
      <input
        type="search"
        aria-label="Поиск по имени и описанию"
        placeholder="Поиск по имени и описанию"
        value={search}
        onChange={(e) => setSearch(e.target.value)}
      />
      <select
        aria-label="Показать объекты"
        value={filter}
        onChange={(e) => setFilter(e.target.value)}
      >
        <option value="">Все</option>
        <option value="favorites">Избранное</option>
        <option value="recent">Недавние</option>
      </select>
      {warning && <p role="alert">Не удалось сохранить список в браузере.</p>}
      {!groups.size && (
        <p role="status">
          {catalog.objects.length ? 'Ничего не найдено.' : 'Нет доступных объектов.'}
        </p>
      )}
      <div className={css.tree}>
        {Array.from(groups, ([schema, objects]) => (
          <Schema
            key={JSON.stringify([schema, filter, !!search.trim()])}
            name={schema}
            expanded={!!search.trim() || !!filter || schema === input.schema}
          >
            {() =>
              objects.map((item) => {
                const id = objectKey(item);
                const active = input.schema === schema && input.table === item.name;
                const favorite = lists.favorites.includes(id);
                return (
                  <div key={id}>
                    <div className={css.row}>
                      <button
                        aria-pressed={active}
                        aria-label={item.name}
                        onClick={() => {
                          save('recent', id);
                          if (!active) choose({ schema, table: item.name });
                        }}
                      >
                        <code>{item.name}</code>
                        <small>{kinds[item.kind]}</small>
                        {item.description && <small>{item.description}</small>}
                      </button>
                      <button
                        aria-label={
                          (favorite ? 'Убрать из избранного ' : 'Добавить в избранное ') + item.name
                        }
                        onClick={() => save('favorites', id)}
                      >
                        <Star aria-hidden size={15} fill={favorite ? 'currentColor' : 'none'} />
                      </button>
                    </div>
                    {active && (
                      <Columns
                        item={item}
                        selected={selection?.names ?? []}
                        setSelected={(names) => setSelection({ item, names })}
                      />
                    )}
                  </div>
                );
              })
            }
          </Schema>
        ))}
      </div>
    </>
  );
}

function Schema({
  name,
  expanded,
  children,
}: {
  name: string;
  expanded: boolean;
  children: () => React.ReactNode;
}) {
  const [open, setOpen] = useState(expanded);
  return (
    <details open={open} onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>
        <ChevronRight size={14} aria-hidden />
        {name}
      </summary>
      {open && children()}
    </details>
  );
}

function Columns({
  item,
  selected,
  setSelected,
}: {
  item: Relation;
  selected: string[];
  setSelected: (names: string[]) => void;
}) {
  const sql = selectSQL(item, selected);
  return (
    <div className={css.columns}>
      {item.columns.map(({ name, type, description }) => (
        <label key={name}>
          <input
            type="checkbox"
            aria-label={name}
            checked={selected.includes(name)}
            onChange={(e) =>
              setSelected(
                e.target.checked ? [...selected, name] : selected.filter((n) => n !== name),
              )
            }
          />
          <span>
            <code>{name}</code> {type}
            {description && <small>{description}</small>}
          </span>
        </label>
      ))}
      {sql && (
        <label className={css.sql}>
          SELECT для копирования
          <textarea
            readOnly
            aria-label="SELECT по выбранным колонкам"
            value={sql}
            rows={4}
            onFocus={(e) => e.target.select()}
          />
          <small>Кнопка «Выполнить» читает все колонки.</small>
        </label>
      )}
    </div>
  );
}
