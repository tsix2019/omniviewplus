import type { OngoingAlert, WidgetSet } from './types';

// Fallback for platforms without widgets (and for TypeScript). Metro picks
// registry.ios.ts / registry.android.ts on the phones (Task 9).
export const widgetSet: WidgetSet | null = null;
export const ongoingAlert: OngoingAlert | null = null;
