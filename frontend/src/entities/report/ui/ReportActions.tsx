import { Menu } from '@mantine/core';
import { ArrowLeft, ChevronDown, Pencil } from 'lucide-react';
import { useRef, type ReactNode } from 'react';
import { Link, useLocation } from 'react-router';
import { editorLink, linkTo } from '../../../shared/routes';
import { ActionBar } from '../../../shared/ui/ActionBar';
import modal from '../../../shared/ui/Confirm.module.css';
import styles from './ReportActions.module.css';

export const reportMenu = {
  position: 'bottom-end',
  middlewares: { size: true },
  transitionProps: { duration: 0 },
  withInitialFocusPlaceholder: false,
  classNames: { dropdown: styles.commands },
} as const;

export function ReportActions({
  id,
  archived,
  history = false,
  manage,
  details,
  children,
}: {
  id?: string;
  archived?: boolean;
  history?: boolean;
  manage?: boolean;
  details?: ReactNode;
  children?: ReactNode;
}) {
  const { state, pathname } = useLocation();
  const dialog = useRef<HTMLDialogElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const fromCatalog = state?.fromCatalog;
  const reportState = { fromCatalog, reportPath: history ? state?.reportPath : pathname };
  return (
    <ActionBar aria-label="Действия отчёта">
      <Link
        to={fromCatalog?.archived === true ? '/reports?archived=true' : '/reports'}
        state={{ catalogKey: fromCatalog?.key }}
      >
        <ArrowLeft size={15} aria-hidden />К каталогу
      </Link>
      {children}
      {id && (
        <Menu {...reportMenu}>
          <Menu.Target>
            <button ref={trigger} type="button">
              <Pencil size={15} aria-hidden />
              Редактировать
              <ChevronDown size={13} aria-hidden />
            </button>
          </Menu.Target>
          <Menu.Dropdown>
            {details && (
              <Menu.Item aria-haspopup="dialog" onClick={() => dialog.current?.showModal()}>
                Полная информация
              </Menu.Item>
            )}
            <Menu.Item
              component={Link}
              to={editorLink(id, archived ? 'json' : undefined)}
              state={{ fromCatalog }}
            >
              {archived ? 'Открыть JSON' : 'Редактор'}
            </Menu.Item>
            {!history && (
              <Menu.Item
                component={Link}
                to={linkTo('/reports/:id/versions', { id })}
                state={reportState}
              >
                Версии описания
              </Menu.Item>
            )}
            {manage && !archived && (
              <Menu.Item
                component={Link}
                to={linkTo('/reports/:id/access', { id })}
                state={reportState}
              >
                Доступ
              </Menu.Item>
            )}
            {manage && (
              <Menu.Item
                component={Link}
                to={linkTo('/reports/:id/links', { id })}
                state={reportState}
              >
                Публичные ссылки
              </Menu.Item>
            )}
          </Menu.Dropdown>
        </Menu>
      )}
      {id && details && (
        <dialog
          ref={dialog}
          className={modal.dialog}
          aria-labelledby="report-details"
          onClose={() => trigger.current?.focus()}
        >
          <h3 id="report-details">Полная информация</h3>
          {details}
          <form method="dialog">
            <p>
              <button>Закрыть</button>
            </p>
          </form>
        </dialog>
      )}
    </ActionBar>
  );
}
