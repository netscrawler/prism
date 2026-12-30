import type { DashboardVariable as Variable } from '../../../shared/api';
import { keysOf, type Definition } from './grid';

export function variableTargets({ panels, tabs = [], items = [] }: Definition) {
  return {
    dashboard: [{ id: undefined, panels: panels.map((panel) => panel.id) }],
    tab: tabs.map(({ id, items }) => ({
      id,
      panels: keysOf(items),
    })),
    group: [...items, ...tabs.flatMap((tab) => tab.items ?? [])].flatMap(
      (item) => item.group ?? [],
    ),
    panel: panels.map(({ id }) => ({ id, panels: [id] })),
  };
}

type Choice = Pick<Variable, 'scope' | 'target' | 'exclude'>;

export function createVariableEditor() {
  // Привязка к объекту переживает правку ID и не передаёт историю новой переменной с тем же ID.
  const history = new WeakMap<Variable, Choice[]>();
  function edit(
    variable: Variable,
    patch: Partial<Variable>,
    targets: ReturnType<typeof variableTargets>,
  ) {
    const next = { ...variable, ...patch };
    let choices = history.get(variable) ?? [];
    if (patch.scope) {
      const { scope, target, exclude } = variable;
      choices = [
        { scope, target, exclude },
        ...choices.filter((c) => c.scope !== scope || c.target !== target),
      ];
      const options = targets[patch.scope];
      const id = patch.target ?? choices.find((c) => c.scope === patch.scope)?.target;
      const option = options.find((item) => item.id === id) ?? options[0];
      next.target = option?.id;
      const saved = choices.find((c) => c.scope === next.scope && c.target === next.target);
      next.exclude = saved?.exclude?.filter((panel) => option?.panels.includes(panel));
    }
    history.set(next, choices);
    return next;
  }
  function prune(definition: Definition) {
    const targets = variableTargets(definition);
    for (const variable of definition.variables ?? []) {
      const choices = history.get(variable);
      if (!choices) continue;
      history.set(
        variable,
        choices.flatMap((choice) => {
          const option = targets[choice.scope].find(({ id }) => id === choice.target);
          if (!option) return [];
          return { ...choice, exclude: choice.exclude?.filter((id) => option.panels.includes(id)) };
        }),
      );
    }
  }
  return { edit, prune };
}
