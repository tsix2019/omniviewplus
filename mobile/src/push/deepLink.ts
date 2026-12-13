// No imports: the widget refresh and the headless background task use this,
// and must not pull the router, the query client or the API session in.

/** Deep link used by Live Activities and the ongoing notification; handled by app/open-alert.tsx. */
export function openAlertUrl(instanceId: string, alertId: number): string {
  return `ovp://open-alert?hub=${encodeURIComponent(instanceId)}&alert=${alertId}`;
}
