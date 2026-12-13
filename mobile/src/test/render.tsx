import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react-native';
import type { ReactElement } from 'react';
import { SafeAreaProvider } from 'react-native-safe-area-context';

import i18n, { initI18n, type Language } from '@/i18n';
import { ThemeProvider } from '@/theme/ThemeProvider';
import type { ColorScheme } from '@/theme/tokens';

// A fixed phone-sized window so SafeAreaProvider renders immediately.
const METRICS = {
  frame: { x: 0, y: 0, width: 390, height: 844 },
  insets: { top: 47, left: 0, right: 0, bottom: 34 },
};

export interface RenderWithProvidersOptions {
  scheme?: ColorScheme;
  language?: Language;
  queryClient?: QueryClient;
}

/** Renders `ui` inside the same providers the app's root layout uses. */
export async function renderWithProviders(
  ui: ReactElement,
  options: RenderWithProvidersOptions = {},
): Promise<Awaited<ReturnType<typeof render>>> {
  initI18n('en');
  await i18n.changeLanguage(options.language ?? 'en');
  const client = options.queryClient ?? new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <SafeAreaProvider initialMetrics={METRICS}>
      <QueryClientProvider client={client}>
        <ThemeProvider mode={options.scheme ?? 'light'}>{ui}</ThemeProvider>
      </QueryClientProvider>
    </SafeAreaProvider>,
  );
}
