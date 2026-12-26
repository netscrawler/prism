import type { ObjectActions } from './generated';

export function validActions(actions: ObjectActions) {
  return (
    typeof actions?.view === 'boolean' &&
    typeof actions.use === 'boolean' &&
    typeof actions.edit === 'boolean' &&
    typeof actions.manage === 'boolean' &&
    (actions.view || actions.use) &&
    (!actions.edit || actions.view) &&
    (!actions.manage || actions.edit)
  );
}
