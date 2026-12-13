import { widgetLabels, formatClock } from '../labels';
import { buildWidgetProps, percent } from '../props';
import type { MobileSummary } from '../summary';

const labels = widgetLabels((key, options) => (options ? `${key}${JSON.stringify(options)}` : key));

const AT = new Date(2026, 11, 10, 9, 5).getTime();

const SUMMARY: MobileSummary = {
  at: AT,
  hub_name: 'home',
  counts: { online: 12, offline: 1, firing: 2, probes_down: 0 },
  devices: [
    { id: 1, name: 'nas', online: true, status: 'online', cpu: 12.46, mem: 48.1, disk_max: 71 },
    { id: 2, name: 'pi', online: false, status: 'offline', cpu: null, mem: null, disk_max: null },
    { id: 3, name: 'spare', online: false, status: 'never', cpu: null, mem: null, disk_max: null },
  ],
  top_alert: { id: 9, severity: 'critical', title: 'nas offline', fired_at: AT - 60_000 },
};

describe('formatting', () => {
  it('rounds percentages and marks unknown values', () => {
    expect(percent(12.46)).toBe('12%');
    expect(percent(null)).toBe('–');
    expect(percent(Number.NaN)).toBe('–');
  });

  it('formats the clock as HH:mm', () => {
    expect(formatClock(AT)).toBe('09:05');
  });
});

describe('buildWidgetProps', () => {
  it('fills all three widgets from a summary', () => {
    const p = buildWidgetProps({ state: 'ok', hubName: 'Home', summary: SUMMARY, labels, deviceIdsChosen: true });
    expect(p.status).toEqual({
      state: 'ok',
      message: '',
      hubName: 'Home',
      online: 12,
      offline: 1,
      firing: 2,
      onlineLabel: 'widget.online',
      offlineLabel: 'widget.offline',
      firingLabel: 'widget.firing',
      updated: 'widget.updated{"time":"09:05"}',
    });
    expect(p.devices.devices).toEqual([
      { name: 'nas', online: true, status: 'online', cpu: '12%', mem: '48%', disk: '71%' },
      { name: 'pi', online: false, status: 'offline', cpu: '–', mem: '–', disk: '–' },
      { name: 'spare', online: false, status: 'never', cpu: '–', mem: '–', disk: '–' },
    ]);
    // A device that never connected is "Not connected", not "Offline" (as the overview).
    expect(p.devices).toMatchObject({ offlineLabel: 'widget.deviceOffline', notConnectedLabel: 'widget.notConnected' });
    expect(p.alert).toMatchObject({
      state: 'ok',
      firing: 2,
      title: 'nas offline',
      severity: 'critical',
      severityLabel: 'severity.critical',
      firingLabel: 'widget.firingCount{"n":2}',
    });
  });

  it('asks for devices when none are chosen', () => {
    const p = buildWidgetProps({
      state: 'ok',
      hubName: 'Home',
      summary: { ...SUMMARY, devices: [] },
      labels,
      deviceIdsChosen: false,
    });
    expect(p.devices).toMatchObject({ state: 'noDevices', message: 'widget.noDevices' });
    expect(p.status.state).toBe('ok');
  });

  it('asks for devices again when none of the chosen ones exists any more', () => {
    const p = buildWidgetProps({
      state: 'ok',
      hubName: 'Home',
      summary: { ...SUMMARY, devices: [] },
      labels,
      deviceIdsChosen: true,
    });
    expect(p.devices).toMatchObject({ state: 'noDevices', message: 'widget.noDevices', devices: [] });
  });

  it('shows the sign-in message on every widget after a 401', () => {
    const p = buildWidgetProps({ state: 'signedOut', hubName: 'Home', summary: null, labels, deviceIdsChosen: true });
    for (const w of [p.status, p.devices, p.alert]) {
      expect(w).toMatchObject({ state: 'signedOut', message: 'widget.signedOut', updated: '' });
    }
  });

  it('carries no hub data while waiting for the first summary', () => {
    const p = buildWidgetProps({ state: 'loading', hubName: 'Home', summary: null, labels, deviceIdsChosen: true });
    for (const w of [p.status, p.devices, p.alert]) expect(w).toMatchObject({ state: 'loading', message: 'widget.loading' });
    expect(p.status).toMatchObject({ online: 0, offline: 0, firing: 0 });
    expect(p.devices.devices).toEqual([]);
    expect(p.alert).toMatchObject({ title: '', severity: 'none', severityLabel: '', firing: 0 });
  });

  it('says there are no alerts', () => {
    const p = buildWidgetProps({
      state: 'ok',
      hubName: 'Home',
      summary: { ...SUMMARY, top_alert: null },
      labels,
      deviceIdsChosen: true,
    });
    expect(p.alert).toMatchObject({ title: 'widget.noAlerts', severity: 'none', severityLabel: '' });
  });

  it('hides the alert title when the user hides notification details', () => {
    const p = buildWidgetProps({
      state: 'ok',
      hubName: 'Home',
      summary: SUMMARY,
      labels,
      deviceIdsChosen: true,
      hideDetails: true,
    });
    expect(p.alert).toMatchObject({ title: 'widget.detailsHidden', severity: 'critical', firing: 2, hubName: '' });
    expect(JSON.stringify(p.alert)).not.toContain('Home');
    expect(JSON.stringify(p)).not.toContain('nas offline');
  });

  it('copies only the fields the widgets show', () => {
    const p = buildWidgetProps({ state: 'ok', hubName: 'Home', summary: SUMMARY, labels, deviceIdsChosen: true });
    const text = JSON.stringify(p);
    // No device or alert ids, no hub address, no raw timestamps.
    expect(text).not.toMatch(/"id"|baseUrl|fired_at|"at"/);
    expect(Object.keys(p.devices.devices[0]).sort()).toEqual(['cpu', 'disk', 'mem', 'name', 'online', 'status']);
  });
});
