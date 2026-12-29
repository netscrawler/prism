import { Fragment, type ReactNode } from 'react';
import type { DashboardLayout } from '../../../shared/api';
import type { gridRows, Group } from '../model/grid';
import css from './Grid.module.css';

type Props = {
  rows: ReturnType<typeof gridRows>;
  panel: (id: string, cell: DashboardLayout) => ReactNode;
  group: (group: Group, content: ReactNode) => ReactNode;
};

export function GridRows({ rows, panel, group }: Props) {
  return rows.map(({ ids, cells, group: item }) => {
    if (!ids.length && !item) return null;
    const row = ids.length ? (
      <div className={css.row}>
        {ids.map((id) => {
          const cell = cells.get(id)!;
          return (
            <div
              key={id}
              className={css.cell}
              style={{
                gridColumn: cell.x + 1 + ' / span ' + cell.w,
                gridRow: cell.y + 1 + ' / span ' + cell.h,
              }}
            >
              {panel(id, cell)}
            </div>
          );
        })}
      </div>
    ) : null;
    return (
      <Fragment key={item ? 'group:' + item.id : 'row:' + ids[0]}>
        {item ? group(item, row) : row}
      </Fragment>
    );
  });
}
