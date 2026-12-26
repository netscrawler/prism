import { createTheme, localStorageColorSchemeManager } from '@mantine/core';

export const themeMode = localStorageColorSchemeManager({ key: 'prism.theme' });

export const theme = createTheme({
  fontFamily: 'Inter Variable, system-ui, sans-serif',
  primaryColor: 'orange',
  fontSizes: { sm: '12px', md: '13px' },
  headings: { fontFamily: 'system-ui, sans-serif', fontWeight: '600' },
  radius: { sm: '6px' },
  defaultRadius: 'sm',
});
