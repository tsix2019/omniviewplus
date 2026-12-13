import { formatClock, type WidgetLabels } from './labels';
import type { MobileSummary } from './summary';
import type { AlertWidgetProps, DevicesWidgetProps, StatusWidgetProps, WidgetState } from './types';

const UNKNOWN = '–';
/** The devices widget shows at most this many devices (the medium size). */
const MAX_DEVICES = 4;

export function percent(value: number | null): string {
  return value === null || !Number.isFinite(value) ? UNKNOWN : `${Math.round(value)}%`;
}

export interface WidgetPropsInput {
  state: Exclude<WidgetState, 'noDevices'>;
  hubName: string;
  /** Used only when state is "ok"; the other states carry no hub data. */
  summary: MobileSummary | null;
  labels: WidgetLabels;
  /** The user picked devices for the devices widget. */
  deviceIdsChosen: boolean;
  /** The user hides notification details (pushPrivacy "generic"): no alert title outside the app. */
  hideDetails?: boolean;
}

export interface WidgetPropsSet {
  status: StatusWidgetProps;
  devices: DevicesWidgetProps;
  alert: AlertWidgetProps;
}

function stateMessage(state: WidgetPropsInput['state'], labels: WidgetLabels): string {
  switch (state) {
    case 'signedOut':
      return labels.signedOut;
    case 'noHub':
      return labels.noHub;
    case 'loading':
      return labels.loading;
    default:
      return '';
  }
}

export function buildWidgetProps(input: WidgetPropsInput): WidgetPropsSet {
  const { state, hubName, labels } = input;
  const summary = state === 'ok' ? input.summary : null;
  const message = stateMessage(state, labels);
  const updated = summary ? labels.updated(formatClock(summary.at)) : '';
  const counts = summary?.counts ?? { online: 0, offline: 0, firing: 0, probes_down: 0 };

  const status: StatusWidgetProps = {
    state,
    message,
    hubName,
    online: counts.online,
    offline: counts.offline,
    firing: counts.firing,
    onlineLabel: labels.online,
    offlineLabel: labels.offline,
    firingLabel: labels.firing,
    updated,
  };

  // Chosen devices the hub no longer has are left out of the summary; with
  // none left the widget asks for a new choice.
  const cells = (summary?.devices ?? []).slice(0, MAX_DEVICES).map((d) => ({
    name: d.name,
    online: d.online,
    status: d.status,
    cpu: percent(d.cpu),
    mem: percent(d.mem),
    disk: percent(d.disk_max),
  }));
  const devicesState: WidgetState =
    state === 'ok' && (!input.deviceIdsChosen || cells.length === 0) ? 'noDevices' : state;
  const devices: DevicesWidgetProps = {
    state: devicesState,
    message: devicesState === 'noDevices' ? labels.noDevices : message,
    hubName,
    devices: cells,
    cpuLabel: labels.cpu,
    memLabel: labels.mem,
    diskLabel: labels.disk,
    offlineLabel: labels.deviceOffline,
    notConnectedLabel: labels.notConnected,
    updated,
  };

  const top = summary?.top_alert ?? null;
  let title = '';
  if (top) title = input.hideDetails ? labels.detailsHidden : top.title;
  else if (summary) title = labels.noAlerts;
  const alert: AlertWidgetProps = {
    state,
    message,
    // Hidden details: neither the alert title nor where it fires (review M2).
    hubName: input.hideDetails ? '' : hubName,
    firing: counts.firing,
    title,
    severity: top ? top.severity : 'none',
    severityLabel: top ? labels.severity(top.severity) : '',
    firingLabel: labels.firingCount(counts.firing),
    updated,
  };

  return { status, devices, alert };
}
