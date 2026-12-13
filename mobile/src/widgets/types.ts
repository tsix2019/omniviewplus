import type { Severity } from '@/api/types';

/**
 * What a widget shows. Anything but "ok" shows `message` instead of data.
 * "loading" is the placeholder written when the hub the widgets show
 * changes (removed, another user, reinstalled), until its first summary.
 */
export type WidgetState = 'ok' | 'signedOut' | 'noHub' | 'noDevices' | 'loading';

// Widgets run in an isolated runtime without i18n, so every text arrives
// already translated and formatted.
//
// These props are all a widget ever gets. expo-widgets stores them where the
// widget extension can read them (the App Group's UserDefaults on iOS, the
// app's SharedPreferences on Android), outside the app lock. So they carry
// only what the widgets show (phase-4 spec 9): no token of any kind, no hub
// address, no device or alert ids, no IP addresses and no probe settings.

export interface StatusWidgetProps {
  state: WidgetState;
  /** Shown instead of the numbers when state is not "ok". */
  message: string;
  hubName: string;
  online: number;
  offline: number;
  firing: number;
  onlineLabel: string;
  offlineLabel: string;
  firingLabel: string;
  updated: string;
}

/** As in the overview: a device that never connected is neither online nor offline. */
export type DeviceCellStatus = 'online' | 'offline' | 'never';

export interface DeviceCell {
  name: string;
  online: boolean;
  /** Show offlineLabel for "offline" and notConnectedLabel for "never". */
  status: DeviceCellStatus;
  cpu: string;
  mem: string;
  disk: string;
}

export interface DevicesWidgetProps {
  state: WidgetState;
  message: string;
  hubName: string;
  devices: DeviceCell[];
  cpuLabel: string;
  memLabel: string;
  diskLabel: string;
  offlineLabel: string;
  notConnectedLabel: string;
  updated: string;
}

export interface AlertWidgetProps {
  state: WidgetState;
  message: string;
  hubName: string;
  firing: number;
  title: string;
  severity: Severity | 'none';
  severityLabel: string;
  firingLabel: string;
  updated: string;
}

export interface AlertActivityProps {
  hubName: string;
  title: string;
  severityLabel: string;
  /** Unix ms; the activity shows the elapsed time since then. */
  firedAt: number;
}

export interface WidgetHandle<P> {
  updateSnapshot(props: P): void;
}

export interface WidgetSet {
  status: WidgetHandle<StatusWidgetProps>;
  devices: WidgetHandle<DevicesWidgetProps>;
  alert: WidgetHandle<AlertWidgetProps>;
}

export interface OngoingAlertInfo {
  /** "<local hub id>:<alert id>" */
  key: string;
  hubInstanceId: string;
  alertId: number;
  /** ovp://open-alert?hub=…&alert=… */
  url: string;
  title: string;
  body: string;
  props: AlertActivityProps;
}

/** Live Activity on iOS, ongoing notification on Android. */
export interface OngoingAlert {
  show(info: OngoingAlertInfo): Promise<void>;
  endAll(): Promise<void>;
}
