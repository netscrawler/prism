import { ArrowLeft } from 'lucide-react';
import type { ReactNode } from 'react';
import { Link, NavLink, useLocation } from 'react-router';
import { linkTo } from '../../../shared/routes';
import { ActionBar } from '../../../shared/ui/ActionBar';
import css from './Datasets.module.css';

export function Actions({ children }: { children?: ReactNode }) {
  const { state } = useLocation();
  return (
    <ActionBar>
      <Link to="/datasets" state={state}>
        <ArrowLeft size={15} aria-hidden /> К наборам данных
      </Link>
      {children}
    </ActionBar>
  );
}

export function Tabs({ id, canView = true }: { id: string; canView?: boolean }) {
  const { state } = useLocation();
  return (
    <nav className={css.tabs} aria-label="Разделы набора данных">
      <NavLink end to={linkTo('/datasets/:id', { id })} state={state}>
        Обзор
      </NavLink>
      {canView && (
        <NavLink to={linkTo('/datasets/:id/edit', { id })} state={state}>
          Редактор
        </NavLink>
      )}
      <NavLink to={linkTo('/datasets/:id/data', { id })} state={state}>
        Данные
      </NavLink>
      {canView && (
        <>
          <NavLink to={linkTo('/datasets/:id/parameters', { id })} state={state}>
            Параметры
          </NavLink>
          <NavLink to={linkTo('/datasets/:id/refresh', { id })} state={state}>
            Обновление
          </NavLink>
        </>
      )}
    </nav>
  );
}
