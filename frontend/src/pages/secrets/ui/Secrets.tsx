import { can, useSessionState } from '../../../entities/session';
import { ResourceList } from '../../../widgets/resource-list';
import styles from '../../../shared/ui/Resource.module.css';
import { readSecrets } from '../api/secrets';
import { SecretCard } from './SecretCard';

export function Secrets({ id }: { id?: string }) {
  const { state } = useSessionState();
  const admin = state.status === 'authenticated' && can(state.me, 'manage_resources');
  return (
    <section className={styles.page} hidden={state.status !== 'authenticated'}>
      {id ? (
        <SecretCard id={id} admin={admin} />
      ) : (
        <ResourceList section="secrets" admin={admin} read={readSecrets} />
      )}
    </section>
  );
}
