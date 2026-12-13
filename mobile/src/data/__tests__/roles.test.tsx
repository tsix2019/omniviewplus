import { act, renderHook } from '@testing-library/react-native';

import { useHubs } from '@/stores/hubs';
import { resetTestState, seedHub } from '@/test/fakeHub';

import { canAck, canUseStatusPages, hasRole, useStatusPagesAvailable } from '../roles';

beforeEach(async () => {
  await resetTestState();
});

describe('role checks', () => {
  it('orders viewer < operator < admin', () => {
    expect(hasRole('viewer', 'operator')).toBe(false);
    expect(hasRole('operator', 'operator')).toBe(true);
    expect(hasRole('admin', 'operator')).toBe(true);
    expect(hasRole('admin', 'admin')).toBe(true);
    expect(hasRole('operator', 'admin')).toBe(false);
  });

  it('lets operators and admins acknowledge unless the session is read-only (B6)', () => {
    expect(canAck('viewer')).toBe(false);
    expect(canAck('operator')).toBe(true);
    expect(canAck('admin')).toBe(true);
    expect(canAck('operator', true)).toBe(false);
    expect(canAck('operator', false)).toBe(true);
  });

  it('shows the status-page entry to operator and above', () => {
    expect(canUseStatusPages('viewer')).toBe(false);
    expect(canUseStatusPages('operator')).toBe(true);
    expect(canUseStatusPages('admin')).toBe(true);
  });
});

describe('useStatusPagesAvailable', () => {
  it('is false without a hub', async () => {
    const view = await renderHook(() => useStatusPagesAvailable());
    expect(view.result.current).toBe(false);
  });

  it('follows the active hub role, including a later role change', async () => {
    const fake = await seedHub({}, { role: 'viewer' });
    const view = await renderHook(() => useStatusPagesAvailable());
    expect(view.result.current).toBe(false);
    await act(async () => {
      useHubs.getState().updateHub(fake.hub.id, { user: { ...fake.hub.user, role: 'operator' } });
    });
    expect(view.result.current).toBe(true);
  });

  it('is false for a signed-out hub', async () => {
    const fake = await seedHub({}, { role: 'admin' });
    await act(async () => {
      useHubs.setState((s) => ({ hubs: s.hubs.map((h) => (h.id === fake.hub.id ? { ...h, signedOut: true } : h)) }));
    });
    const view = await renderHook(() => useStatusPagesAvailable());
    expect(view.result.current).toBe(false);
  });
});
