import { useState } from 'react';
import { Link, useNavigate } from 'react-router';
import {
  copyExploration,
  listExplorations,
  listExplorationVersions,
  readError,
  pages,
  type ExplorationSummary,
  type ExplorationVersion,
} from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import type { useWorkspace } from '../model/draft';
import { Access } from './Access';
import { Comments } from './Comments';
import css from './Exploration.module.css';

const levels = { view: 'Просмотр', execute: 'Выполнение', edit: 'Правка', manage: 'Управление' };
const link = (id: string) => '/exploration?id=' + id;

function List({ account, id }: { account: string; id?: string }) {
  const list = useSourceQuery(['exploration', account, 'documents', id], true, async (signal) =>
    id
      ? pages<ExplorationVersion>((query) =>
          listExplorationVersions({ path: { exploration_id: id }, query, signal }),
        )
      : pages<ExplorationSummary>((query) => listExplorations({ query, signal })),
  );
  if (list.isFetching) return <p role="status">Загружаем список…</p>;
  if (list.error)
    return (
      <p role="alert">
        {list.error.message} <button onClick={() => void list.refetch()}>Повторить</button>
      </p>
    );
  if (!list.data?.length) return <p>Пока нет сохранённых исследований.</p>;
  return (
    <ul className={css.entries}>
      {list.data.map((item) =>
        'id' in item ? (
          <li key={item.id}>
            <div>
              <Link to={link(item.id)}>{item.name}</Link>
            </div>
            <small>
              {item.owner_id === account ? 'Моё' : 'Общее'} · {levels[item.level]} · Версия{' '}
              {item.version}
            </small>
          </li>
        ) : (
          <li key={item.version}>
            <Link to={link(id!) + '&version=' + item.version}>Версия {item.version}</Link>
            <div>{item.author_id ?? 'Удалённый пользователь'}</div>
            <small>{new Date(item.created_at).toLocaleString('ru-RU')}</small>
          </li>
        ),
      )}
    </ul>
  );
}

export function Documents({
  workspace,
  account,
  historical,
  hasResults,
}: {
  workspace: ReturnType<typeof useWorkspace>;
  account: string;
  historical: boolean;
  hasResults: boolean;
}) {
  const { formDirty, setFormDirty, base, doc, update, save, dirty, editable, saving, error } =
    workspace;
  const { panel, setPanel } = workspace;
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState('');
  const [written, setWritten] = useState<number>();
  const [notice, setNotice] = useState('');
  const navigate = useNavigate();
  if (!doc || !base) return null;
  const { saved, etag } = base;
  const current = saved && !historical;
  const saveBeforeAccess =
    !historical && saved?.level === 'manage' && saved.owner_id !== account && dirty;
  const canSave = !saved || editable;
  const toggle = (label: string) => (
    <button
      disabled={busy || formDirty || (label === 'Доступ' && saveBeforeAccess)}
      aria-expanded={panel === label}
      onClick={() => setPanel(panel === label ? '' : label)}
    >
      {label}
    </button>
  );
  async function perform(action: () => Promise<void>) {
    setBusy(true);
    setWritten(undefined);
    setFailure('');
    setNotice('');
    try {
      await action();
    } catch (e) {
      setFailure(e instanceof Error ? e.message : 'Не удалось выполнить действие.');
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className={css.history} aria-label="Документ исследования">
      <div className={css.bar}>
        {saved && (
          <>
            <Link to="/exploration">К черновику</Link>
            <strong>{saved.document.name}</strong>
            <small>
              Версия {saved.version} · {historical ? 'Архив' : levels[saved.level]}
            </small>
          </>
        )}
        {toggle('Каталог исследований')}
        {toggle(saved ? 'Описание и заметки' : 'Сохранить как…')}
        {saved && (
          <>
            {toggle('Версии')}
            {toggle('Обсуждение')}
            {historical ? (
              <Link to={link(saved.id)}>Текущая версия</Link>
            ) : (
              <>
                {saved.level === 'manage' && toggle('Доступ')}
                <button
                  disabled={busy}
                  onClick={() =>
                    void perform(async () => {
                      try {
                        await navigator.clipboard.writeText(
                          new URL(link(saved.id), location.origin).href,
                        );
                      } catch {
                        throw new Error('Скопируйте ссылку из адресной строки.');
                      }
                      setNotice('Ссылка скопирована. Для открытия нужен доступ.');
                    })
                  }
                >
                  Скопировать ссылку
                </button>
                <button
                  disabled={busy || formDirty || (editable && dirty)}
                  onClick={() =>
                    void perform(async () => {
                      const result = await copyExploration({ path: { exploration_id: saved.id } });
                      if (!result.data) throw readError(result);
                      await navigate(link(result.data.id));
                    })
                  }
                >
                  Создать копию
                </button>
              </>
            )}
          </>
        )}
        {canSave && (saved || panel === 'Сохранить как…') && (
          <button
            className={css.save}
            disabled={
              busy || formDirty || saving || !!error || !doc.name?.trim() || (!!saved && !dirty)
            }
            onClick={() =>
              void perform(async () => {
                setWritten(await save(base, doc));
              })
            }
          >
            {saved ? 'Сохранить версию' : 'Сохранить исследование'}
          </button>
        )}
      </div>
      {saveBeforeAccess && <small>Перед изменением прав сохраните версию исследования.</small>}
      {formDirty && (
        <small>
          {panel === 'Доступ'
            ? 'Сохраните или отмените изменения прав перед переходом.'
            : 'Отправьте или очистите комментарий перед переходом.'}
        </small>
      )}
      {saved && dirty && current ? (
        <p role="status">
          Есть изменения относительно версии {saved.version}. По ссылке откроется сохранённая версия
          без текущих правок и результатов.
        </p>
      ) : (
        written && <p role="status">Сохранена версия {written}</p>
      )}
      {hasResults && (
        <small>
          Сохраняется только описание. Перед закрытием скачайте обработанные строки актуального
          ответа через «Текущий результат» → «Скачать JSON». При следующем открытии заново загрузите
          файл или выполните запрос и повторите локальные преобразования.
        </small>
      )}
      {notice && <p role="status">{notice}</p>}
      {failure && <p role="alert">{failure}</p>}
      {panel === 'Каталог исследований' && <List account={account} />}
      {panel === 'Версии' && saved && <List key={saved.version} account={account} id={saved.id} />}
      <div inert={busy}>
        {panel === 'Обсуждение' && saved && (
          <Comments onDirty={setFormDirty} key={saved.version} saved={saved} />
        )}
        {panel === 'Доступ' && current && saved.level === 'manage' && (
          <Access
            onDirty={setFormDirty}
            id={saved.id}
            etag={etag}
            onSaved={(next) => {
              workspace.accessChanged(next, account);
              setNotice('Права сохранены.');
            }}
          />
        )}
      </div>
      {(panel === 'Описание и заметки' || panel === 'Сохранить как…') && (
        <div className={css.metadata}>
          <label>
            Название исследования
            <input
              required
              readOnly={!canSave}
              value={doc.name ?? ''}
              onChange={(e) => update({ ...doc, name: e.target.value })}
            />
          </label>
          <label>
            Описание
            <textarea
              readOnly={!canSave}
              value={doc.description ?? ''}
              onChange={(e) => update({ ...doc, description: e.target.value })}
            />
          </label>
          <label>
            Заметки
            <textarea
              readOnly={!canSave}
              value={doc.notes ?? ''}
              onChange={(e) => update({ ...doc, notes: e.target.value })}
            />
          </label>
        </div>
      )}
    </section>
  );
}
