import { useEffect, useState } from 'preact/hooks';

type ResolvedColorScheme = 'light' | 'dark';

const getSystemColorScheme = (): ResolvedColorScheme => {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
    return 'light';
  }

  return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
};

/** Resolves a configured color scheme, with 'system' following the visitor's device. */
export function useColorScheme(configuredColorScheme: 'system' | 'light' | 'dark' = 'light'): ResolvedColorScheme {
  const [systemColorScheme, setSystemColorScheme] = useState<ResolvedColorScheme>(getSystemColorScheme);

  useEffect(() => {
    if (
      configuredColorScheme !== 'system'
      || typeof window === 'undefined'
      || typeof window.matchMedia !== 'function'
    ) {
      return;
    }

    const colorSchemeQuery = window.matchMedia('(prefers-color-scheme: dark)');
    const syncColorScheme = () => {
      setSystemColorScheme(colorSchemeQuery.matches ? 'dark' : 'light');
    };

    syncColorScheme();
    if (typeof colorSchemeQuery.addEventListener === 'function') {
      colorSchemeQuery.addEventListener('change', syncColorScheme);
      return () => colorSchemeQuery.removeEventListener('change', syncColorScheme);
    }

    colorSchemeQuery.addListener(syncColorScheme);
    return () => colorSchemeQuery.removeListener(syncColorScheme);
  }, [configuredColorScheme]);

  return configuredColorScheme === 'system' ? systemColorScheme : configuredColorScheme;
}
