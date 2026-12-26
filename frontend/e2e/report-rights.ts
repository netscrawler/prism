export const readerRights = {
  actions: { view: true, use: true, edit: false, manage: false },
  group_names: [],
  groups_partial: false,
};
export const ownerRights = {
  ...readerRights,
  actions: { view: true, use: true, edit: true, manage: true },
};
