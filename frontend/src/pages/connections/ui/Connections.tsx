import { can, useSessionState } from '../../../entities/session';
import { ResourceList } from '../../../widgets/resource-list';
import styles from '../../../shared/ui/Resource.module.css';
import { readConnections } from '../api/connections';
import { kindNames } from '../model/kinds';
import { ConnectionCard } from './ConnectionCard';

export function Connections({ id }: { id?: string }) {
  const { state } = useSessionState();
  if (state.status === 'authenticated' && !can(state.me, 'administration')) return null;
  return (
    <section className={styles.page} hidden={state.status !== 'authenticated'}>
      {id ? (
        <ConnectionCard id={id} />
      ) : (
        <ResourceList section="connections" admin kindNames={kindNames} read={readConnections} />
      )}
    </section>
  );
}
