import type { Severity } from '@/api/types';
import type { Translate } from '@/push/constants';

export interface WidgetLabels {
  online: string;
  offline: string;
  firing: string;
  cpu: string;
  mem: string;
  disk: string;
  deviceOffline: string;
  /** A device that has never connected (not "offline"). */
  notConnected: string;
  noAlerts: string;
  signedOut: string;
  noHub: string;
  noDevices: string;
  loading: string;
  /** Replaces the alert title when the user hides notification details. */
  detailsHidden: string;
  /** Title of the ongoing alert when details are hidden. */
  criticalFiring: string;
  firingCount(n: number): string;
  updated(time: string): string;
  severity(severity: Severity): string;
  ongoingBody(hub: string): string;
}

export function widgetLabels(t: Translate): WidgetLabels {
  return {
    online: t('widget.online'),
    offline: t('widget.offline'),
    firing: t('widget.firing'),
    cpu: t('widget.cpu'),
    mem: t('widget.mem'),
    disk: t('widget.disk'),
    deviceOffline: t('widget.deviceOffline'),
    notConnected: t('widget.notConnected'),
    noAlerts: t('widget.noAlerts'),
    signedOut: t('widget.signedOut'),
    noHub: t('widget.noHub'),
    noDevices: t('widget.noDevices'),
    loading: t('widget.loading'),
    detailsHidden: t('widget.detailsHidden'),
    criticalFiring: t('widget.criticalFiring'),
    firingCount: (n) => t('widget.firingCount', { n }),
    updated: (time) => t('widget.updated', { time }),
    severity: (severity) => t(`severity.${severity}`),
    ongoingBody: (hub) => t('push.ongoingBody', { hub }),
  };
}

/** Local time as HH:mm. */
export function formatClock(ms: number): string {
  const d = new Date(ms);
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
}
