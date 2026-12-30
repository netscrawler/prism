import { Check, ChevronDown, LogOut, Monitor, Moon, Sun } from 'lucide-react';
import { type FocusEvent, useId, useRef, useState } from 'react';
import { Link, NavLink, useLocation } from 'react-router';
import { can, useListReturn, useSessionState } from '../entities/session';
import type { Me } from '../shared/api';
import { Avatar } from '../shared/ui/Avatar';
import { administration, personal, type MenuItem } from './Router';
import styles from './Shell.module.css';

const themes = [
  ['light', 'Светлая', Sun],
  ['dark', 'Тёмная', Moon],
  ['auto', 'Системная', Monitor],
] as const;

export type ThemeMode = (typeof themes)[number][0];

export function AccountMenu({
  me,
  mode,
  setMode,
  onLogout,
}: {
  me: Me | undefined;
  mode: ThemeMode;
  setMode: (mode: ThemeMode) => void;
  onLogout: () => void;
}) {
  const id = useId();
  const { pathname } = useLocation();
  const { version } = useSessionState();
  const { remember } = useListReturn(version);

  const popover = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const [expanded, setExpanded] = useState(false);
  const name = me?.display_name.trim() || me?.login || '';
  const [, label, Icon] = themes.find(([value]) => value === mode)!;
  const themeLabel = (
    <>
      <Icon size={15} aria-hidden />
      Тема {label}
      <ChevronDown size={13} aria-hidden />
    </>
  );

  function closeOnBlur({ relatedTarget }: FocusEvent) {
    if (
      relatedTarget &&
      relatedTarget !== trigger.current &&
      !popover.current?.contains(relatedTarget)
    )
      popover.current?.hidePopover();
  }

  function close() {
    popover.current?.hidePopover();
    trigger.current?.focus({ preventScroll: true });
  }

  function link({ path, label, action, icon: Icon }: MenuItem) {
    if (!me || !can(me, action)) return null;
    if (path === '/connections' && pathname.startsWith('/secrets'))
      return (
        <Link key={path} to={path} onClick={close} aria-current="location">
          <Icon aria-hidden size={15} />
          {label}
        </Link>
      );
    return (
      <NavLink
        key={path}
        to={path}
        onClick={() => {
          if ((pathname === '/profile' || pathname === '/profile/tokens') && path === '/password')
            remember('account-menu-trigger', null);
          close();
        }}
      >
        <Icon aria-hidden size={15} />
        {label}
      </NavLink>
    );
  }

  return (
    <>
      <button
        id={me ? 'account-menu-trigger' : undefined}
        ref={trigger}
        className={me ? styles.identity : styles.theme}
        aria-label={me ? `Меню пользователя, ${name}` : undefined}
        aria-expanded={open}
        popoverTarget={id}
        onBlur={closeOnBlur}
      >
        {me ? (
          <>
            <Avatar name={name} />
            <span>{name}</span>
            <ChevronDown size={13} aria-hidden />
          </>
        ) : (
          themeLabel
        )}
      </button>
      <div
        id={id}
        ref={popover}
        className={styles.account}
        popover="auto"
        onBlur={closeOnBlur}
        onBeforeToggle={({ newState }) => {
          if (newState === 'open') setExpanded(false);
        }}
        onToggle={({ currentTarget, newState }) => {
          setOpen(newState === 'open');
          if (newState === 'open' && !currentTarget.contains(document.activeElement))
            currentTarget.querySelector<HTMLElement>('a, button')?.focus();
        }}
      >
        {me && (
          <>
            <strong>{name}</strong>
            {!me.must_change_password && personal.map(link)}
            {can(me, 'administration') && (
              <>
                <strong>Администрирование</strong>
                {administration.map(link)}
              </>
            )}
            <hr />
            <button
              className={styles.theme}
              aria-expanded={expanded}
              onClick={() => setExpanded((value) => !value)}
            >
              {themeLabel}
            </button>
          </>
        )}
        {(!me || expanded) &&
          themes.map(([value, label, Icon]) => (
            <button
              key={value}
              aria-pressed={mode === value}
              onClick={() => {
                close();
                setMode(value);
              }}
            >
              <Icon aria-hidden size={15} />
              {label}
              {mode === value && <Check size={15} aria-hidden />}
            </button>
          ))}
        {me && (
          <>
            <hr />
            <button
              onClick={() => {
                close();
                onLogout();
              }}
            >
              <LogOut aria-hidden size={15} />
              Выйти
            </button>
          </>
        )}
      </div>
    </>
  );
}
