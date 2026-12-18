import { MantineProvider } from '@mantine/core';
import { useEffect, useRef, useState } from 'react';
import { theme } from './theme';
import styles from './Shell.module.css';

export function isShellPath(pathname: string): boolean {
  return pathname === '/' || /^\/reports\/[0-9A-Fa-f-]+\/?$/.test(pathname);
}

export function Shell() {
  const [scheme, setScheme] = useState<'dark' | 'light'>('dark');
  const [updateAvailable, setUpdateAvailable] = useState(false);
  const deferButton = useRef<HTMLButtonElement>(null);
  const returnFocus = useRef<HTMLElement | null>(null);
  const knownPage = isShellPath(window.location.pathname);

  useEffect(() => {
    function showUpdate(event: Event) {
      event.preventDefault();
      if (document.activeElement instanceof HTMLElement) {
        returnFocus.current = document.activeElement;
      }
      setUpdateAvailable(true);
    }

    window.addEventListener('vite:preloadError', showUpdate);
    return () => window.removeEventListener('vite:preloadError', showUpdate);
  }, []);

  useEffect(() => {
    if (updateAvailable) deferButton.current?.focus();
  }, [updateAvailable]);

  function deferUpdate() {
    setUpdateAvailable(false);
    returnFocus.current?.focus();
  }

  return (
    <MantineProvider theme={theme} forceColorScheme={scheme} withCssVariables={false} withGlobalClasses={false}>
      <div className={styles.shell}>
        <header className={styles.header}>
          <span className={styles.brand}>Support Bot</span>
          <button type="button" onClick={() => setScheme(scheme === 'dark' ? 'light' : 'dark')}>
            {scheme === 'dark' ? 'Светлая тема' : 'Тёмная тема'}
          </button>
        </header>
        <main className={styles.main}>
          {knownPage ? (
            <h1>Кабинет отчётов</h1>
          ) : (
            <>
              <h1>Страница не найдена</h1>
              <p>Проверьте адрес или вернитесь в кабинет.</p>
              <a href="/">В кабинет</a>
            </>
          )}
          {updateAvailable && (
            <section className={styles.notice} aria-labelledby="update-title" onKeyDown={(event) => {
              if (event.key === 'Escape') deferUpdate();
            }}>
              <div role="alert">
                <h2 id="update-title">Доступна новая версия кабинета</h2>
                <p>Часть страницы не загрузилась. Сохраните изменения перед обновлением.</p>
              </div>
              <div className={styles.actions}>
                <button type="button" ref={deferButton} onClick={deferUpdate}>Позже</button>
                <button type="button" onClick={() => window.location.reload()}>Обновить страницу</button>
              </div>
            </section>
          )}
        </main>
      </div>
    </MantineProvider>
  );
}
