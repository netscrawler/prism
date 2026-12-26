import { can, useSessionState } from '../../../entities/session';
import { ResourceList } from '../../../widgets/resource-list';
import styles from '../../../shared/ui/Resource.module.css';
import { readSecrets } from '../api/secrets';
import { SecretCard } from './SecretCard';

export function Secrets({ id }: { id?: string }) {
  const { state } = useSessionState();
  if (state.status === 'authenticated' && !can(state.me, 'read_resources')) return null;
  return (
    <section className={styles.page} hidden={state.status !== 'authenticated'}>
      {id ? <SecretCard id={id} /> : <ResourceList section="secrets" admin read={readSecrets} />}
    </section>
  );
}
