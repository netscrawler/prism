import {
  Activity,
  Cable,
  Check,
  ChevronDown,
  ContactRound,
  KeyRound,
  LogOut,
  Monitor,
  Moon,
  Network,
  ScrollText,
  Sun,
  UserRound,
  UsersRound,
} from 'lucide-react';
import { type FocusEvent, useId, useRef, useState } from 'react';
import { NavLink, useLocation } from 'react-router';
import { can, useListReturn, useSessionState } from '../entities/session';
import type { Me } from '../shared/api';
import { Avatar } from '../shared/ui/Avatar';
import { administration, personal } from './Router';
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
  me: Me;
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
  const name = me.display_name.trim() || me.login;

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

  function link({ path, label, action }: (typeof personal | typeof administration)[number]) {
    if (!can(me, action)) return null;
    const Icon = {
      '/profile': UserRound,
      '/password': KeyRound,
      '/users': UsersRound,
      '/groups': ContactRound,
      '/ldap-mappings': Network,
      '/connections': Cable,
      '/audit': ScrollText,
      '/system': Activity,
    }[path];
    return (
      <NavLink
        key={path}
        to={path}
        onClick={() => {
          if (pathname === '/profile' && path === '/password')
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
        id="account-menu-trigger"
        ref={trigger}
        className={styles.identity}
        aria-label="Меню пользователя"
        aria-expanded={open}
        popoverTarget={id}
        onBlur={closeOnBlur}
      >
        <Avatar name={name} />
        <span>{name}</span>
        <ChevronDown size={13} aria-hidden />
      </button>
      <div
        id={id}
        ref={popover}
        className={styles.account}
        popover="auto"
        onBlur={closeOnBlur}
        onToggle={({ currentTarget, newState }) => {
          setOpen(newState === 'open');
          if (newState === 'open') currentTarget.querySelector<HTMLElement>('a, button')?.focus();
        }}
      >
        <strong>{name}</strong>
        {!me.must_change_password && personal.map(link)}
        {can(me, 'administration') && (
          <>
            <strong>Администрирование</strong>
            {administration.map(link)}
          </>
        )}
        <strong>Тема</strong>
        {themes.map(([value, label, Icon]) => (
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
      </div>
    </>
  );
}
