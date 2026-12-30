import type { HotkeyItem } from '@mantine/hooks';

export const searchShortcut: HotkeyItem = [
  'Alt+S',
  (event) => {
    if (event.defaultPrevented || document.querySelector('dialog[open], :popover-open')) return;
    event.preventDefault();
    document.getElementById('report-search')?.focus();
  },
  { preventDefault: false, usePhysicalKeys: true },
];
