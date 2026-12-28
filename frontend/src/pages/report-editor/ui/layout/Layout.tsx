import {
  CircleAlert,
  ChartColumn,
  ArrowLeft,
  ArrowRight,
  GripVertical,
  Heading,
  Copy,
  Minus,
  Table2,
  Hash,
  Type,
  type LucideIcon,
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
  tableIssue,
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
import { axisDefaults } from '../../model/layout/chart';
import { Chart } from './Chart';
import { blockHeight, frameHeight, useResize } from './useResize';
import { Click } from './Click';
import { Formats } from './Formats';
import { Table } from './Table';
import { Metric } from './Metric';
import { Text } from './Text';
import styles from './Layout.module.css';
import { useRevealField, type NodeTarget } from '../reveal';

const icons: Record<string, LucideIcon> = {
  table: Table2,
  chart: ChartColumn,
  metric: Hash,
  heading: Heading,
  text: Type,
  divider: Minus,
};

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

function blockContent(block: Block, fields: BlockProps['fieldsByTable']) {
  if (block.type === 'divider') return <span className={styles.divider} />;
  if (block.type === 'heading') return <strong>{block.text}</strong>;
  if (block.type === 'text') return block.text;
  const Icon = icons[block.type]!;
  return (
    <>
      <strong>
        <Icon size={15} />
        {block.title || block.label || block.table || types[block.type]}
      </strong>
      {block.table && (block.title || block.label) && <code>{block.table}</code>}
      {block.type === 'table' && <span>{columnTitles(block, fields)}</span>}
    </>
  );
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
  const [local, setLocal] = useState<{ text: string; place: Place }>();
  function restore(): Place {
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
    return { tab: Math.max(0, tab) };
  }
  const selection = local?.text === text ? local.place : restore();
  const [failure, setFailure] = useState<{ text: string; message: string }>();
  const [confirm, setConfirm] = useState<{
    text: string;
    title: string;
    action: string;
    detail: string;
    apply: () => void;
  }>();
  const [drag, setDrag] = useState<{ text: string; from: Place | string }>();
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
  const maximum = block && row ? free(row) + block.w : 0;
  const resize = useResize(readOnly ? undefined : block, maximum);
  const selected = resize.preview ?? block;
  const tabId = active?.id;
  const blockId = block?.id;
  useLayoutEffect(() => {
    if (
      layoutSelection.output !== output ||
      layoutSelection.tab !== tabId ||
      layoutSelection.block !== blockId
    )
      selectLayout({ output, tab: tabId, block: blockId });
  }, [layoutSelection, output, tabId, blockId, selectLayout]);
  const container = useRef<HTMLElement>(null);
  const revealField = useRevealField(target ?? (block && sample.errors?.get(block.id)));
  const handled = useRef<NodeTarget>(undefined);
  useLayoutEffect(() => {
    if (!target || target === handled.current) return;
    const jump = parsed && layoutField(target.field, parsed);
    if (!jump) return onMissing();
    const { place, field } = jump;
    if (place && (place.tab !== tab || place.row !== at.row || place.block !== at.block)) {
      setLocal({ text, place });
      return;
    }
    handled.current = target;
    const hint = field === 'kind' && !block?.kind ? 'Выберите вид графика' : target.message;
    if (!revealField(container.current, field, hint)) onMissing();
  }, [target, parsed, text, tab, at.row, at.block, block, onMissing, revealField]);
  if (!('page' in result)) return result;
  function select(next: Place) {
    if (target) onDismiss();
    setLocal({ text, place: next });
  }
  const model = result;
  const { page } = model;
  const noun = block ? 'блок' : 'вкладку';
  const position = at.block ?? tab;
  const count = block ? row!.blocks.length : (tabs?.length ?? 0);
  const title = block
    ? types[block.type] + ' · ' + block.id
    : 'Вкладка ' + active?.title + ' · ' + active?.id;
  const targets = rows
    .flatMap((line, i) => line.blocks.map((b, j) => ({ id: b.id, row: i, block: j })))
    .filter((b) => b.id !== blockId);
  function commit(change: () => string, next = at, group = false) {
    if (readOnly) return;
    try {
      if (group) typing.current ??= crypto.randomUUID();
      const changed = change();
      onCommit(changed, group ? typing.current : undefined);
      setLocal({ text: changed, place: next });
      setFailure(undefined);
    } catch (error) {
      setFailure({ text, message: (error as Error).message });
    }
  }
  function place(target: Place, source: Place | 'copy' | undefined, change: () => string) {
    const { next, available, below } = model.place(target, source);
    const apply = () => commit(change, next);
    if (!below) return apply();
    setConfirm({
      text,
      title: 'Разместить блок ниже?',
      action: 'Разместить ниже',
      detail:
        'Рядом доступно колонок — ' +
        available +
        '. Ниже блок поместится без изменения ширины соседей.',
      apply,
    });
  }
  function add(kind: string, target = at) {
    place(target, undefined, () => model.addBlock(target, kind, inputs.tables));
  }
  function move(from: Place, to: Place) {
    const change = () => model.move(from, to);
    if (from.block === undefined) commit(change, to);
    else place(to, from, change);
  }
  function duplicate() {
    const change = () => model.duplicate(at);
    if (block) place(at, 'copy', change);
    else commit(change, { tab: tab + 1 });
  }
  function changeType(type: string) {
    const changed = model.changeType(at, type);
    const apply = () => commit(() => changed.text);
    if (!changed.lost.length) return apply();
    setConfirm({
      text,
      title: 'Изменить тип выбранного блока?',
      action: 'Изменить тип',
      detail:
        title + ' → ' + types[type] + '. Будут удалены настройки ' + changed.lost.join(', ') + '.',
      apply,
    });
  }
  function remove() {
    const ids = active?.rows.flatMap((line) => line.blocks.map((b) => b.id));
    const affected =
      !block && ids?.length ? ' Вместе с вкладкой будут удалены блоки ' + ids.join(', ') + '.' : '';
    setConfirm({
      text,
      title: 'Удалить ' + noun + '?',
      action: 'Удалить',
      detail: title + '.' + affected,
      apply: () => commit(() => model.remove(at), { tab: block ? tab : Math.max(0, tab - 1) }),
    });
  }
  function drop(e: DragEvent, to: Place) {
    e.preventDefault();
    e.stopPropagation();
    if (drag?.text !== text || readOnly) return;
    const { from } = drag;
    setDrag(undefined);
    if (typeof from === 'string') add(from, to);
    else if (from.block !== undefined || to.row === undefined) move(from, to);
  }
  function draggable(from: Place | string) {
    return {
      draggable: !readOnly,
      onDragStart: (e: DragEvent) => {
        e.dataTransfer.effectAllowed = typeof from === 'string' ? 'copy' : 'move';
        e.dataTransfer.setData('text/plain', '');
        setDrag({ text, from });
      },
      onDragEnd: () => {
        setDrag(undefined);
      },
      onDragOver: (e: DragEvent) => {
        if (drag) e.preventDefault();
      },
      onDrop: (e: DragEvent) => {
        if (typeof from !== 'string') drop(e, from);
      },
      onClick: () => (typeof from === 'string' ? add(from) : select(from)),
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
  const inputHint = model.inputHint(inputs.tables);
  const editable = !readOnly && (!tabs || !!active);
  const empty = !rows.some((line) => line.blocks.length);
  return (
    <section
      className={styles.layout}
      data-dragging={drag?.text === text || undefined}
      ref={container}
      aria-label="Структурный макет"
      onBlur={() => {
        typing.current = undefined;
      }}
    >
      {editable && (
        <aside className={styles.palette} aria-label="Добавить блок">
          <h3>Добавить</h3>
          {Object.entries(types).map(([type, label], i) => {
            const Icon = icons[type]!;
            return (
              <button
                key={type}
                {...draggable(type)}
                data-field={i === 0 ? '/properties/layout' : undefined}
                aria-label={'Добавить · ' + label}
              >
                <Icon size={15} />
                {label}
              </button>
            );
          })}
        </aside>
      )}
      <div>
        <div className={styles.toolbar}>
          <h3>Структурный макет</h3>
          {!readOnly && (
            <button
              disabled={!preview.start || !!inputHint}
              onClick={() => void preview.start?.(model.sample)}
            >
              Получить выборку
            </button>
          )}
          <span role="status">
            {[sample.status, inputHint, preview.hint].filter(Boolean).join(' · ')}
          </span>
          {!readOnly && (
            <button
              onClick={() =>
                tabs && tabs.length > 1
                  ? setConfirm({
                      text,
                      title: 'Объединить вкладки?',
                      action: 'Объединить',
                      detail:
                        'Все блоки сохранятся в порядке вкладок. Названия и ID вкладок будут удалены.',
                      apply: convert,
                    })
                  : convert()
              }
            >
              {tabs ? 'Объединить вкладки' : 'Разбить на вкладки'}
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
        <div
          className={styles.canvas}
          onDragOver={(e) => e.preventDefault()}
          onDrop={(e) => drop(e, { tab })}
        >
          {rows.map(
            (item, i) =>
              item.blocks.length > 0 && (
                <div
                  key={i}
                  className={styles.grid}
                  onDragOver={(e) => e.preventDefault()}
                  onDrop={(e) => drop(e, { tab, row: i })}
                >
                  {item.blocks.map((original, j) => {
                    const b = original === block ? selected! : original;
                    const place = { tab, row: i, block: j };
                    return (
                      <div key={b.id} className={styles.cell} style={{ gridColumn: 'span ' + b.w }}>
                        <button
                          className={styles.block}
                          style={{ minHeight: sampled ? undefined : blockHeight(b) }}
                          {...draggable(place)}
                          aria-label={
                            'Блок ' +
                            b.id +
                            ' · ' +
                            types[b.type] +
                            (b.title ? ' · ' + b.title : '')
                          }
                          aria-pressed={original === block}
                        >
                          {!sampled && blockContent(b, inputs.fieldsByTable)}
                          {sampled && original === block && !sample.errors?.has(b.id) && (
                            <GripVertical size={15} aria-hidden />
                          )}
                        </button>
                        {previewBlock(b, place)}
                        {original === block &&
                          resize.handles((size) =>
                            commit(() => model.resize(at, size.w, size.height_px)),
                          )}
                      </div>
                    );
                  })}
                </div>
              ),
          )}
          {empty && (
            <p className={styles.empty}>
              {tabs && !active
                ? 'Пока нет вкладок.'
                : editable
                  ? 'Выберите блок слева или перетащите его сюда.'
                  : 'Нет блоков.'}
            </p>
          )}
        </div>
        <Formats
          dictionaries={inputs.dictionaries}
          rows={tabs?.flatMap((t) => t.rows) ?? rows}
          selected={model.formats}
          readOnly={readOnly}
          onChange={(values) => commit(() => model.setFormats(values))}
        />
      </div>
      <aside className={styles.panel}>
        <header>
          {(active || block) && (
            <h3 aria-live="polite" tabIndex={-1} data-field="block">
              {title} · {position + 1} из {count}
            </h3>
          )}
          {failure?.text === text && (
            <p role="alert" className={styles.error}>
              {failure.message}
            </p>
          )}
        </header>
        {(active || block) && (
          <section>
            {active && !block && (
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
                      max={maximum}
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
                  {selected.type !== 'chart' && ' Если содержимое выше, блок растянется.'}
                  {resize.preview &&
                    selected.w === maximum &&
                    ' Максимум колонок — ' + maximum + '.'}
                </p>
              </>
            )}
            {!readOnly && (
              <>
                <div className={styles.bar}>
                  {[-1, 1].map((delta) => {
                    const Icon = delta < 0 ? ArrowLeft : ArrowRight;
                    const next = position + delta;
                    return (
                      <button
                        key={delta}
                        aria-label={'Переместить ' + noun + (delta < 0 ? ' раньше' : ' позже')}
                        disabled={next < 0 || next >= count}
                        onClick={() => move(at, block ? { ...at, block: next } : { tab: next })}
                      >
                        <Icon size={15} />
                      </button>
                    );
                  })}
                  <button onClick={duplicate}>
                    <Copy size={15} />
                    Дублировать {noun}
                  </button>
                  <button className={styles.error} aria-label={'Удалить ' + noun} onClick={remove}>
                    <Trash2 size={15} />
                  </button>
                </div>
                {block && (
                  <>
                    <label>
                      Изменить тип выбранного
                      <select value={block.type} onChange={(e) => changeType(e.target.value)}>
                        {Object.entries(types).map(([value, label]) => (
                          <option key={value} value={value}>
                            {label}
                          </option>
                        ))}
                      </select>
                    </label>
                    {targets.length > 0 && (
                      <label>
                        Разместить после
                        <select
                          value=""
                          onChange={(e) => {
                            const dest = targets.find((b) => b.id === e.target.value)!;
                            const after = dest.row !== at.row || dest.block < at.block!;
                            move(at, { tab, row: dest.row, block: dest.block + Number(after) });
                          }}
                        >
                          <option value="" disabled>
                            Выберите блок
                          </option>
                          {targets.map(({ id }) => (
                            <option key={id} value={id}>
                              {id}
                            </option>
                          ))}
                        </select>
                      </label>
                    )}
                    {tabs && tabs.length > 1 && (
                      <label>
                        Перенести на вкладку
                        <select
                          value={tab}
                          onChange={(e) => move(at, { tab: Number(e.target.value) })}
                        >
                          {tabs.map((item, i) => (
                            <option key={item.id} value={i}>
                              {item.title} · {item.id}
                            </option>
                          ))}
                        </select>
                      </label>
                    )}
                  </>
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
          title={confirm.title}
          action={confirm.action}
          onCancel={() => setConfirm(undefined)}
          onConfirm={() => {
            setConfirm(undefined);
            confirm.apply();
          }}
        >
          {confirm.detail}
        </Confirm>
      )}
    </section>
  );
}

function BlockFields(props: BlockProps) {
  const { block, readOnly, tables, set } = props;
  const table = String(block.table ?? '');
  function selectTable(next: string) {
    if (block.type !== 'chart') return set(['table'], next);
    props.patch([], { table: next, ...axisDefaults(block, props.fieldTypes.get(next)) });
  }
  const issue = tableIssue(block, tables);
  if (!validFields(block, props.defs))
    return <p role="alert">Проверьте поля блока «{String(block.id)}» в JSON.</p>;
  if (block.type === 'heading' || block.type === 'text') return <Text {...props} />;
  return (
    <fieldset disabled={readOnly}>
      <label>
        Входная таблица
        <select
          name="table"
          aria-invalid={!!issue}
          aria-describedby={issue ? 'table-issue' : undefined}
          required
          value={table}
          onChange={(e) => selectTable(e.target.value)}
        >
          <option disabled value="">
            Выберите таблицу
          </option>
          {table && issue && (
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
      {issue && (
        <p role="alert" id="table-issue" className={styles.error}>
          Блок «{String(block.id)}». {issue}
        </p>
      )}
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
