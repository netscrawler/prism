import { Plus } from 'lucide-react';
import { Link } from 'react-router';
import { can, useSessionState } from '../../../entities/session';
import { listLdapMappings, type LdapMapping } from '../../../shared/api';
import { linkTo } from '../../../shared/routes';
import { RequestId } from '../../../shared/ui/RequestId';
import styles from '../../../shared/ui/Resource.module.css';
import { useGroups, targetName } from '../model';
import { DirectoryPreview } from './DirectoryPreview';
import { DirectoryList } from './DirectoryList';
import { MappingForm } from './MappingForm';

export function Mappings({ id }: { id?: string }) {
  const { state } = useSessionState();
  const active = state.status === 'authenticated' && can(state.me, 'administration');
  return (
    <section className={styles.page} hidden={!active}>
      {id ? <MappingForm key={id} id={id} /> : active && <MappingList />}
    </section>
  );
}

function MappingList() {
  const groups = useGroups(true);
  const names = groups.error ? [] : (groups.data ?? []);
  return (
    <>
      <header className={styles.row}>
        <h2>Сопоставления AD</h2>
      </header>
      <div className={styles.columns}>
        <section>
          {groups.error && (
            <div role="alert">
              Не удалось загрузить имена групп. Показаны ID. {groups.error.message}
              {'requestId' in groups.error && typeof groups.error.requestId === 'string' && (
                <RequestId requestId={groups.error.requestId} />
              )}
            </div>
          )}
          <DirectoryList<LdapMapping>
            resource="ldap-mappings"
            load={listLdapMappings}
            action={(remember) => (
              <Link
                id="create-mapping"
                onClick={() => remember('create-mapping')}
                className={styles.create}
                state={{ fromMappings: true }}
                to="/ldap-mappings/new"
              >
                <Plus size={15} aria-hidden />
                Создать сопоставление
              </Link>
            )}
            empty="Сопоставлений пока нет."
            onRefresh={() => void groups.refetch()}
          >
            {(rows, remember) => (
              <table className={styles.list}>
                <thead>
                  <tr>
                    <th>Группа AD</th>
                    <th>Назначение</th>
                  </tr>
                </thead>
                <tbody>
                  {rows.map((rule) => (
                    <tr key={rule.id}>
                      <td>
                        <Link
                          id={rule.id}
                          to={linkTo('/ldap-mappings/:id', { id: rule.id })}
                          state={{ fromMappings: true }}
                          onClick={() => remember(rule.id)}
                        >
                          {rule.ad_group_dn || rule.ad_group_guid}
                        </Link>
                        {rule.ad_group_dn && (
                          <div>
                            <code>{rule.ad_group_guid}</code>
                          </div>
                        )}
                      </td>
                      <td>
                        {targetName(rule, names)}
                        {rule.kind === 'access_group' && <div>Группа доступа</div>}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </DirectoryList>
        </section>
        <aside>
          <DirectoryPreview groups={names} />
        </aside>
      </div>
    </>
  );
}
