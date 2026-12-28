import {
  CircleAlert,
  ArrowDown,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  Copy,
  GripVertical,
  Plus,
  Trash2,
} from 'lucide-react';
import { useLayoutEffect, useMemo, useRef, useState, type DragEvent } from 'react';
import { flushSync } from 'react-dom';
import { useDraft } from '../../../../entities/report-draft';
import { Confirm } from '../../../../shared/ui/Confirm';
import {
  blockTypes as types,
  free,
  layout,
  minHeight,
  maxHeight,
  type Block,
  type Place,
} from '../../model/layout/rows';
import { Code } from '../../../../shared/ui/code-editor/Code';
import { useSample } from '../../model/layout/useSample';
import type { useNodePreview } from '../../model/usePreview';
import { PreviewParameters, PreviewError } from '../Preview';
import { PreviewFrame } from '../PreviewFrame';
import { validFields, type BlockProps } from './fields';
import { Chart } from './Chart';
import { blockHeight, frameHeight, useResize } from './useResize';
import { Click } from './Click';
import { Formats } from './Formats';
import { Table } from './Table';
import { Metric } from './Metric';
import { Text } from './Text';
import styles from './Layout.module.css';
import { useRevealField, type NodeTarget } from '../reveal';

type Props = Pick<
  BlockProps,
  'report' | 'fieldTypes' | 'tables' | 'fieldsByTable' | 'dictionaries' | 'defs'
> & {
  preview: ReturnType<typeof useNodePreview>;
  target?: NodeTarget;
  onMissing: () => void;
  onDismiss: () => void;
  text: string;
  output: string;
  index: number;
  readOnly: boolean;
  onCommit: (text: string, group?: string) => void;
  hints: string[];
};

function columnTitles(block: BlockProps['block'], fields: BlockProps['fieldsByTable']) {
  if (Array.isArray(block.columns) && block.columns.length) {
    return block.columns
      .map(
        (column) =>
          (typeof column?.title === 'string' && column.title) ||
          (typeof column?.field === 'string' ? column.field : ''),
      )
      .join(' · ');
  }
  return typeof block.table === 'string' ? fields.get(block.table)?.join(' · ') : undefined;
}

function layoutField(pointer: string, model: ReturnType<typeof layout>) {
  if (pointer === '/properties/layout') return { field: pointer, place: undefined };
  const path = pointer.replace(/^\/properties\/layout\//, '');
  if (path.startsWith('page/')) return { field: path, place: undefined };
  const match =
    /^(?:tabs\/(0|[1-9]\d*)\/)?(?:rows\/(0|[1-9]\d*)\/blocks\/(0|[1-9]\d*)\/)?(.+)$/.exec(path);
  if (!match) return;
  const [, tabIndex, rowIndex, blockIndex, field] = match;
  if (!!model.tabs !== (tabIndex !== undefined) || !field || field.startsWith('page/')) return;
  const tab = Number(tabIndex ?? 0);
  const rows = model.tabs?.[tab]?.rows ?? model.rows;
  if (!rows) return;
  if (rowIndex === undefined) {
    if (model.tabs && (field === 'id' || field === 'title')) return { place: { tab }, field };
    return;
  }
  const row = Number(rowIndex);
  const block = Number(blockIndex);
  if (rows[row]?.blocks[block]) return { place: { tab, row, block }, field };
}

function EditValue({
  name,
  min,
  max,
  placeholder,
  value,
  readOnly,
  save,
}: {
  name: string;
  min?: number;
  max?: number;
  placeholder?: string;
  value: string | number;
  readOnly: boolean;
  save: (value: string, badInput: boolean) => void;
}) {
  const { layoutSelection, selectLayout } = useDraft();
  const draft = layoutSelection.input?.name === name ? layoutSelection.input.value : undefined;
  function setDraft(input?: string) {
    selectLayout({
      ...layoutSelection,
      input: input === undefined ? undefined : { name, value: input },
    });
  }
  return (
    <input
      type={min === undefined ? 'text' : 'number'}
      min={min}
      max={max}
      placeholder={placeholder}
      name={name}
      data-local-key=""
      value={draft ?? value}
      onChange={(event) => setDraft(event.target.value)}
      readOnly={readOnly}
      onBlur={(event) => {
        const { badInput } = event.currentTarget.validity;
        if (badInput || (draft !== undefined && draft !== String(value)))
          save(draft ?? '', badInput);
        setDraft(undefined);
      }}
      onKeyDown={(event) => {
        if (event.key === 'Escape') {
          event.currentTarget.value = String(value);
          setDraft(undefined);
        }
        if (event.key === 'Enter') event.currentTarget.blur();
      }}
    />
  );
}

export default function Layout({
  preview,
  target,
  onMissing,
  onDismiss,
  text,
  output,
  index,
  readOnly,
  onCommit,
  hints,
  ...inputs
}: Props) {
  const result = useMemo(() => {
    try {
      return layout(text, index);
    } catch (error) {
      return (
        <p role="alert" className={styles.error}>
          {(error as Error).message}
        </p>
      );
    }
  }, [text, index]);
  const { layoutSelection, selectLayout } = useDraft();
  const [selection, setSelection] = useState<Place>(() => {
    if (!('page' in result) || layoutSelection.output !== output) return { tab: 0 };
    const tabs = result.tabs ?? [{ id: undefined, rows: result.rows ?? [] }];
    if (layoutSelection.block) {
      for (const [tab, group] of tabs.entries()) {
        for (const [row, line] of group.rows.entries()) {
          const block = line.blocks.findIndex((b) => b.id === layoutSelection.block);
          if (block >= 0) return { tab, row, block };
        }
      }
      return { tab: 0 };
    }
    const tab = tabs.findIndex((t) => t.id === layoutSelection.tab);
    return tab < 0 ? { tab: 0 } : { tab, row: layoutSelection.row };
  });
  const [kind, setKind] = useState('table');
  const [failure, setFailure] = useState<{ text: string; message: string }>();
  const [confirm, setConfirm] = useState<{ text: string; action: 'merge' | 'remove' }>();
  const drag = useRef<{ text: string; from: Place }>(null);
  const typing = useRef<string | undefined>(undefined);
  const parsed = 'page' in result ? result : undefined;
  const sample = useSample(preview, parsed?.sample);
  const tabs = parsed?.tabs;
  const tab = tabs?.[selection.tab] ? selection.tab : 0;
  const active = tabs?.[tab];
  const rows = active?.rows ?? parsed?.rows ?? [];
  const row = selection.row === undefined ? undefined : rows[selection.row];
  const block = selection.block === undefined ? undefined : row?.blocks[selection.block];
  const at: Place = { tab, row: row && selection.row, block: block && selection.block };
  const sampled = !!sample.page?.html || !!sample.pending;
  const resize = useResize(
    readOnly ? undefined : block,
    block && row ? free(row) + block.w : 0,
    sampled,
  );
  const selected = resize.preview ?? block;
  const tabId = active?.id;
  const blockId = block?.id;
  const rowIndex = block ? undefined : at.row;
  useLayoutEffect(() => {
    if (
      layoutSelection.output !== output ||
      layoutSelection.tab !== tabId ||
      layoutSelection.row !== rowIndex ||
      layoutSelection.block !== blockId
    )
      selectLayout({ output, tab: tabId, row: rowIndex, block: blockId });
  }, [layoutSelection, output, tabId, rowIndex, blockId, selectLayout]);
  const container = useRef<HTMLElement>(null);
  const revealField = useRevealField(target ?? (block && sample.errors?.get(block.id)));
  const handled = useRef<NodeTarget>(undefined);
  useLayoutEffect(() => {
    if (!target || target === handled.current) return;
    const jump = parsed && layoutField(target.field, parsed);
    if (!jump) return onMissing();
    const { place, field } = jump;
    if (place && (place.tab !== tab || place.row !== at.row || place.block !== at.block)) {
      setSelection(place);
      return;
    }
    handled.current = target;
    const hint = field === 'kind' && !block?.kind ? 'Выберите вид графика' : target.message;
    if (!revealField(container.current, field, hint)) onMissing();
  }, [target, parsed, tab, at.row, at.block, block, onMissing, revealField]);
  if (!('page' in result)) return result;
  function select(next: Place) {
    if (target) onDismiss();
    setSelection(next);
  }
  const model = result;
  const { page } = model;
  const noun = block ? 'блок' : row ? 'строку' : 'вкладку';
  const position = at.block ?? at.row ?? tab;
  const count = block ? row!.blocks.length : row ? rows.length : (tabs?.length ?? 0);
  const title = block
    ? types[block.type] + ' · ' + block.id
    : row
      ? 'Строка ' + (at.row! + 1)
      : 'Вкладка ' + active?.title;
  function sibling(i: number) {
    return block ? { ...at, block: i } : row ? { tab, row: i } : { tab: i };
  }
  function commit(change: () => string, next = at, group = false) {
    if (readOnly) return;
    try {
      if (group) typing.current ??= crypto.randomUUID();
      onCommit(change(), group ? typing.current : undefined);
      setSelection(next);
      setFailure(undefined);
    } catch (error) {
      setFailure({ text, message: (error as Error).message });
    }
  }
  function move(from: Place, to: Place) {
    commit(() => model.move(from, to), to);
  }
  function drop(e: DragEvent, to: Place) {
    e.preventDefault();
    e.stopPropagation();
    if (drag.current?.text !== text || readOnly) return;
    const { from } = drag.current;
    drag.current = null;
    if (from.row === undefined) {
      if (to.row === undefined) move(from, to);
      else
        setFailure({
          text,
          message: 'Перетащите вкладку на другую вкладку, чтобы поменять порядок.',
        });
    } else if (from.block === undefined) {
      move(from, {
        tab: to.tab,
        row: to.row ?? tabs![to.tab]!.rows.length - Number(from.tab === to.tab),
      });
    } else if (to.row !== undefined) {
      move(from, {
        ...to,
        block: to.block ?? rows[to.row]!.blocks.length - Number(from.row === to.row),
      });
    } else {
      select(from);
      setFailure({
        text,
        message:
          'Выберите строку нужной вкладки в поле «Перенести в строку». Если строк ещё нет, сначала добавьте строку на вкладке.',
      });
    }
  }
  function draggable(place: Place) {
    return {
      draggable: !readOnly,
      onDragStart: (e: DragEvent) => {
        e.dataTransfer.effectAllowed = 'move';
        e.dataTransfer.setData('text/plain', '');
        drag.current = { text, from: place };
      },
      onDragEnd: () => {
        drag.current = null;
      },
      onDragOver: (e: DragEvent) => {
        if (drag.current) e.preventDefault();
      },
      onDrop: (e: DragEvent) => drop(e, place),
      onClick: () => select(place),
    };
  }
  function previewBlock(item: Block, place: Place) {
    const height = frameHeight(item);
    if (sample.pending) return <div aria-hidden style={{ height }} />;
    if (!sample.page?.html) return null;
    const issue = sample.errors?.get(item.id);
    if (issue) {
      const correct = () => {
        flushSync(() => select(place));
        if (!revealField(container.current, issue.path.slice(1), issue.message))
          revealField(container.current, 'block', issue.message);
      };
      return (
        <div className={styles.issue} role="alert">
          <span>
            <CircleAlert aria-hidden size={15} />
            {issue.message}
          </span>
          <button onClick={correct}>
            Исправить<span className={styles.srOnly}> блок {item.id}</span>
          </button>
        </div>
      );
    }
    return (
      <div>
        <PreviewFrame
          html={sample.page.html}
          hashes={sample.page.script_hashes}
          blockId={item.id}
          height={height}
        />
      </div>
    );
  }
  function convert() {
    commit(() => model.convert(), { tab: 0 });
  }
  const merging = confirm?.action === 'merge';
  return (
    <section
      className={styles.layout}
      ref={container}
      aria-label="Структурный макет"
      onBlur={() => {
        typing.current = undefined;
      }}
    >
      <div>
        <div className={styles.toolbar}>
          <h3>Структурный макет</h3>
          {!readOnly && (
            <button disabled={!preview.start} onClick={() => void preview.start?.(model.sample)}>
              Получить выборку
            </button>
          )}
          <span role="status">{[sample.status, preview.hint].filter(Boolean).join(' · ')}</span>
          {!readOnly && (
            <button
              onClick={() =>
                tabs && tabs.length > 1 ? setConfirm({ text, action: 'merge' }) : convert()
              }
            >
              {tabs ? 'Объединить в строки' : 'Разбить на вкладки'}
            </button>
          )}
        </div>
        <PreviewParameters preview={preview} />
        {sample.error && <PreviewError preview={preview} />}
        {sample.failure && (
          <p className={styles.error} role="alert">
            {sample.failure}
          </p>
        )}
        {tabs && (
          <div className={styles.tabs}>
            {tabs.map((item, i) => (
              <button
                key={i}
                aria-label={'Вкладка ' + item.id + ' · ' + item.title}
                aria-pressed={i === tab}
                {...draggable({ tab: i })}
              >
                {item.title || item.id}
              </button>
            ))}
            {!readOnly && (
              <button onClick={() => commit(() => model.addTab(), { tab: tabs.length })}>
                <Plus size={15} />
                Добавить вкладку
              </button>
            )}
          </div>
        )}
        {rows.map((item, i) => {
          const place = { tab, row: i };
          const blocks =
            selected && item === row
              ? item.blocks.map((b) => (b === block ? selected : b))
              : item.blocks;
          const remaining = free({ blocks });
          return (
            <div
              key={i}
              className={styles.row}
              onDragOver={(e) => e.preventDefault()}
              onDrop={(e) => drop(e, place)}
            >
              <div className={styles.bar}>
                <button {...draggable(place)} aria-pressed={at.row === i && !block}>
                  {!readOnly && <GripVertical size={15} />}Строка {i + 1}
                </button>
                <span>Свободно {remaining} из 12</span>
              </div>
              <div className={styles.grid}>
                {blocks.map((b, j) => (
                  <div key={b.id} className={styles.cell} style={{ gridColumn: 'span ' + b.w }}>
                    <button
                      className={styles.block}
                      style={{ minHeight: sampled ? undefined : blockHeight(b) }}
                      {...draggable({ ...place, block: j })}
                      aria-pressed={at.row === i && at.block === j}
                    >
                      <span className={styles.srOnly}>Блок {b.id} · </span>
                      <strong>{b.title || b.label || b.text?.slice(0, 100) || b.id}</strong>
                      <span>
                        {types[b.type]} · {b.w}/12
                      </span>
                      {b.table && <code>← {b.table}</code>}
                      {!sample.page && !sample.pending && b.type === 'table' && (
                        <span>{columnTitles(b, inputs.fieldsByTable)}</span>
                      )}
                    </button>
                    {previewBlock(b, { ...place, block: j })}
                    {b === selected &&
                      resize.handles((size) =>
                        commit(() => model.resize(at, size.w, size.height_px)),
                      )}
                  </div>
                ))}
                {remaining > 0 && (
                  <button
                    className={styles.space}
                    style={{ gridColumn: 'span ' + remaining }}
                    onClick={() => select(place)}
                    aria-label={'Выбрать строку ' + (i + 1)}
                  >
                    {!item.blocks.length ? 'Пустая строка' : remaining}
                  </button>
                )}
              </div>
            </div>
          );
        })}
        {!rows.length && (
          <p className={styles.empty}>
            {tabs && !active ? 'Пока нет вкладок.' : 'Пока нет строк.'}
          </p>
        )}
        {!readOnly && (!tabs || active) && (
          <button
            className={styles.add}
            data-field="/properties/layout"
            onClick={() => commit(() => model.addRow(tab), { tab, row: rows.length })}
          >
            <Plus size={15} />
            Добавить строку
          </button>
        )}
        <Formats
          dictionaries={inputs.dictionaries}
          rows={tabs?.flatMap((t) => t.rows) ?? rows}
          selected={model.formats}
          readOnly={readOnly}
          onChange={(values) => commit(() => model.setFormats(values))}
        />
      </div>
      <aside className={styles.panel}>
        {failure?.text === text && (
          <p role="alert" className={styles.error}>
            {failure.message}
          </p>
        )}
        {(active || row) && (
          <section>
            <h3 aria-live="polite" tabIndex={-1} data-field="block">
              {row && !block ? 'Строка' : title + ' ·'} {position + 1} из {count}
            </h3>
            {active && !row && (
              <>
                <label>
                  ID вкладки
                  <EditValue
                    name="id"
                    value={active.id}
                    readOnly={readOnly}
                    save={(value) => commit(() => model.setTab(tab, 'id', value))}
                  />
                </label>
                <label>
                  Название вкладки
                  <input
                    name="title"
                    value={active.title}
                    readOnly={readOnly}
                    onChange={(e) =>
                      commit(() => model.setTab(tab, 'title', e.target.value), at, true)
                    }
                  />
                </label>
              </>
            )}
            {selected && (
              <>
                <div className={styles.dimensions}>
                  <label>
                    Ширина блока
                    <EditValue
                      name="w"
                      min={1}
                      max={12}
                      value={selected.w}
                      readOnly={readOnly}
                      save={(value) => commit(() => model.resize(at, Number(value)))}
                    />
                  </label>
                  <label>
                    Высота блока, пикс.
                    <EditValue
                      name="height_px"
                      min={minHeight(selected.type)}
                      max={maxHeight}
                      value={selected.height_px ?? ''}
                      readOnly={readOnly}
                      placeholder="Авто"
                      save={(value, badInput) => {
                        const px = badInput ? NaN : value ? Number(value) : null;
                        commit(() => model.resize(at, selected.w, px));
                      }}
                    />
                  </label>
                </div>
                <p>
                  {selected.type === 'chart' ? 'Высота области графика' : 'Минимальная высота'} от{' '}
                  {minHeight(selected.type)} до {maxHeight} пикс.
                  {sampled &&
                    selected.height_px &&
                    selected.type !== 'chart' &&
                    selected.height_px < frameHeight(selected) &&
                    ` Для просмотра доступно ${frameHeight(selected)} пикс. с прокруткой.`}
                </p>
              </>
            )}
            {!readOnly && (
              <>
                <div className={styles.bar}>
                  {[-1, 1].map((delta) => {
                    const [earlier, later] =
                      row && !block ? [ArrowUp, ArrowDown] : [ArrowLeft, ArrowRight];
                    const Icon = delta < 0 ? earlier : later;
                    const next = position + delta;
                    return (
                      <button
                        key={delta}
                        aria-label={'Переместить ' + noun + (delta < 0 ? ' раньше' : ' позже')}
                        disabled={next < 0 || next >= count}
                        onClick={() => move(at, sibling(next))}
                      >
                        <Icon size={15} />
                      </button>
                    );
                  })}
                  <button onClick={() => commit(() => model.duplicate(at), sibling(position + 1))}>
                    <Copy size={15} />
                    Дублировать {noun}
                  </button>
                  <button
                    className={styles.error}
                    aria-label={'Удалить ' + noun}
                    onClick={() => setConfirm({ text, action: 'remove' })}
                  >
                    <Trash2 size={15} />
                  </button>
                </div>
                {block ? (
                  <label>
                    Перенести в строку
                    <select
                      value={tab + ':' + at.row}
                      onChange={(e) => {
                        const [t, r] = e.target.value.split(':').map(Number);
                        const destination = (tabs?.[t!]?.rows ?? rows)[r!]!;
                        move(at, { tab: t!, row: r!, block: destination.blocks.length });
                      }}
                    >
                      {(tabs ?? [{ id: '', title: '', rows }]).flatMap((t, i) =>
                        t.rows.map((_, j) => (
                          <option key={i + ':' + j} value={i + ':' + j}>
                            {tabs && t.title + ' · ' + t.id + ' · '}Строка {j + 1}
                          </option>
                        )),
                      )}
                    </select>
                  </label>
                ) : (
                  row &&
                  tabs &&
                  tabs.length > 1 && (
                    <label>
                      Перенести на вкладку
                      <select
                        value={tab}
                        onChange={(e) => {
                          const t = Number(e.target.value);
                          move(at, { tab: t, row: tabs[t]!.rows.length });
                        }}
                      >
                        {tabs.map((item, i) => (
                          <option key={i} value={i}>
                            {item.title} · {item.id}
                          </option>
                        ))}
                      </select>
                    </label>
                  )
                )}
                {row && (
                  <div className={styles.bar}>
                    <select
                      aria-label="Тип блока"
                      value={kind}
                      onChange={(e) => setKind(e.target.value)}
                    >
                      {Object.entries(types).map(([v, label]) => (
                        <option key={v} value={v}>
                          {label}
                        </option>
                      ))}
                    </select>
                    <button
                      onClick={() =>
                        commit(() => model.addBlock({ tab, row: at.row }, kind), {
                          ...at,
                          block: row.blocks.length,
                        })
                      }
                    >
                      <Plus size={15} />
                      Добавить блок
                    </button>
                  </div>
                )}
              </>
            )}
          </section>
        )}
        {block && block.type !== 'divider' && (
          <section key={block.id}>
            <BlockFields
              {...inputs}
              block={block}
              hints={hints}
              readOnly={readOnly}
              set={(key, value, typing) =>
                commit(() => model.editBlock(at).set(key, value), at, typing)
              }
              patch={(key, changes) => commit(() => model.editBlock(at).patch(key, changes))}
              move={(key, from, to) => commit(() => model.editBlock(at).move(key, from, to))}
            />
          </section>
        )}
        <section>
          <h3>Страница</h3>
          <label>
            Ориентация A4
            <select
              name="page/orientation"
              value={page.orientation}
              disabled={readOnly}
              onChange={(e) => commit(() => model.setPage('orientation', e.target.value))}
            >
              <option value="portrait">Книжная</option>
              <option value="landscape">Альбомная</option>
            </select>
          </label>
          <label>
            Заголовок страницы
            <input
              name="page/title"
              value={page.title ?? ''}
              readOnly={readOnly}
              placeholder="По умолчанию — заголовок выхода"
              onChange={(e) => commit(() => model.setPage('title', e.target.value), at, true)}
            />
          </label>
          <p>
            Подстановки CEL в колонтитулах, например <code>{'${report.title}'}</code>
          </p>
          {(['header', 'footer'] as const).map((key) => (
            <Code
              key={key}
              label={key === 'header' ? 'Верхний колонтитул' : 'Нижний колонтитул'}
              language="cel"
              name={'page/' + key}
              value={page[key] ?? ''}
              hints={hints}
              readOnly={readOnly}
              onChange={(value) => commit(() => model.setPage(key, value), at, true)}
            />
          ))}
        </section>
      </aside>
      {confirm?.text === text && !readOnly && (
        <Confirm
          title={merging ? 'Объединить вкладки?' : 'Удалить ' + noun + '?'}
          action={merging ? 'Объединить' : 'Удалить'}
          onCancel={() => setConfirm(undefined)}
          onConfirm={() => {
            setConfirm(undefined);
            if (merging) convert();
            else
              commit(
                () => model.remove(at),
                block ? { tab, row: at.row } : row ? { tab } : { tab: Math.max(0, tab - 1) },
              );
          }}
        >
          {merging
            ? 'Все строки сохранятся в порядке вкладок. Названия и ID вкладок будут удалены.'
            : title +
              '. ' +
              (block
                ? 'Блок и его настройки будут удалены.'
                : row
                  ? 'Строка и все её блоки будут удалены.'
                  : 'Все строки и блоки вкладки будут удалены.')}
        </Confirm>
      )}
    </section>
  );
}

function BlockFields(props: BlockProps) {
  const { block, readOnly, tables, set } = props;
  const table = String(block.table ?? '');
  const fields = props.fieldsByTable.get(table) ?? [];
  const missing = table && !tables.includes(table);
  if (!validFields(block, props.defs))
    return <p role="alert">Проверьте поля блока «{String(block.id)}» в JSON.</p>;
  if (block.type === 'heading' || block.type === 'text') return <Text {...props} />;
  return (
    <fieldset disabled={readOnly}>
      <label>
        Входная таблица
        <select name="table" value={table} onChange={(e) => set(['table'], e.target.value)}>
          <option disabled value="">
            Выберите таблицу
          </option>
          {missing && (
            <option disabled value={table}>
              {table}
            </option>
          )}
          {tables.map((t) => (
            <option key={t} value={t}>
              {t}
            </option>
          ))}
        </select>
      </label>
      {missing && (
        <p role="alert">
          Блок «{String(block.id)}» ссылается на недоступную таблицу «{table}».
        </p>
      )}
      {!tables.length && <p>Подключите вход на вкладке «Схема».</p>}
      <datalist id="block-fields">
        {fields.map((f) => (
          <option key={f} value={f} />
        ))}
      </datalist>
      {block.type === 'metric' ? (
        <Metric {...props} />
      ) : (
        <>
          {block.type === 'chart' ? <Chart {...props} /> : <Table {...props} />}
          <Click {...props} />
        </>
      )}
    </fieldset>
  );
}
