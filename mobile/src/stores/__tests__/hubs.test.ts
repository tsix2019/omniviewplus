import AsyncStorage from '@react-native-async-storage/async-storage';
import * as SecureStore from 'expo-secure-store';

import { hubRecord, mobileToken, newHub, resetStores } from '@/test/fixtures';

import { getHubToken, getHubTokens, getSessionToken, selectActiveHub, useHubs } from '../hubs';
import { loadTokens, saveTokens } from '../secureTokens';

beforeEach(async () => {
  await resetStores();
});

function record(id: string) {
  return useHubs.getState().hubs.find((h) => h.id === id);
}

describe('hubs store', () => {
  it('adds a hub, makes it active and keeps the tokens out of AsyncStorage', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));

    expect(hub.id).toMatch(/^[A-Za-z0-9]+$/);
    expect(hub.name).toBe('mon.example.com');
    expect(hub.signedOut).toBe(false);
    expect(useHubs.getState().activeHubId).toBe(hub.id);
    expect(selectActiveHub(useHubs.getState())).toEqual(hub);

    expect(await getHubToken(hub.id)).toBe(mobileToken('a'));
    expect(await loadTokens(hub.id)).toEqual(newHub('x').tokens);

    const persisted = (await AsyncStorage.getItem('ovp.hubs.v1')) ?? '';
    expect(persisted).toContain('https://mon.example.com');
    expect(persisted).not.toContain('ovp_mob_');
    expect(persisted).not.toContain('ovp_wgt_');
  });

  it('uses the server name when there is one', async () => {
    const hub = await useHubs.getState().addHub({ ...newHub('https://mon.example.com'), name: 'Home' });
    expect(hub.name).toBe('Home');
  });

  it('replaces the record when the same address is added again', async () => {
    const first = await useHubs.getState().addHub(newHub('https://mon.example.com', 'a'));
    await useHubs.getState().signOutHub(first.id);
    const second = await useHubs.getState().addHub(newHub('https://mon.example.com', 'b'));

    expect(second.id).toBe(first.id);
    expect(second.addedAt).toBe(first.addedAt);
    expect(second.signedOut).toBe(false);
    expect(useHubs.getState().hubs).toHaveLength(1);
    expect(await getHubToken(first.id)).toBe(mobileToken('b'));
  });

  it('keeps the old tokens when saving the new ones fails', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com', 'a'));
    (SecureStore.setItemAsync as jest.Mock).mockRejectedValueOnce(new Error('keychain unavailable'));

    await expect(useHubs.getState().addHub(newHub('https://mon.example.com', 'b'))).rejects.toThrow('keychain');

    expect(useHubs.getState().hubs).toEqual([hub]);
    expect(await getHubToken(hub.id)).toBe(mobileToken('a'));
  });

  it('switches the active hub', async () => {
    const a = await useHubs.getState().addHub(newHub('https://a.example.com'));
    const b = await useHubs.getState().addHub(newHub('https://b.example.com'));
    expect(useHubs.getState().activeHubId).toBe(b.id);
    useHubs.getState().setActiveHub(a.id);
    expect(useHubs.getState().activeHubId).toBe(a.id);
    useHubs.getState().setActiveHub('missing');
    expect(useHubs.getState().activeHubId).toBe(a.id);
  });

  it('removes a hub, deletes its tokens and picks another active hub', async () => {
    const a = await useHubs.getState().addHub(newHub('https://a.example.com'));
    const b = await useHubs.getState().addHub(newHub('https://b.example.com'));
    await useHubs.getState().removeHub(b.id);

    expect(useHubs.getState().hubs.map((h) => h.id)).toEqual([a.id]);
    expect(useHubs.getState().activeHubId).toBe(a.id);
    expect(await getHubTokens(b.id)).toBeNull();
    expect(await loadTokens(b.id)).toBeNull();

    await useHubs.getState().removeHub(a.id);
    expect(useHubs.getState().activeHubId).toBeNull();
  });

  it('prefers a signed-in hub when the active one is removed', async () => {
    const a = await useHubs.getState().addHub(newHub('https://a.example.com'));
    const b = await useHubs.getState().addHub(newHub('https://b.example.com'));
    const c = await useHubs.getState().addHub(newHub('https://c.example.com'));
    await useHubs.getState().signOutHub(a.id);
    await useHubs.getState().removeHub(c.id);
    expect(useHubs.getState().activeHubId).toBe(b.id);
  });

  it('signs a hub out: the record stays, the tokens go', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    const pending = useHubs.getState().signOutHub(hub.id);
    // The flag flips before the secure-store call finishes.
    expect(record(hub.id)?.signedOut).toBe(true);
    await pending;

    expect(useHubs.getState().hubs).toHaveLength(1);
    expect(useHubs.getState().activeHubId).toBe(hub.id);
    expect(await getHubToken(hub.id)).toBeNull();
    expect(await loadTokens(hub.id)).toBeNull();
  });

  it('ignores sign-out for unknown hubs', async () => {
    await expect(useHubs.getState().signOutHub('missing', mobileToken('a'))).resolves.toBe(false);
    expect(useHubs.getState().hubs).toEqual([]);
  });

  it('updates hub details', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    useHubs.getState().updateHub(hub.id, { name: 'Lab', version: '0.6.1' });
    expect(useHubs.getState().hubs[0]).toMatchObject({ name: 'Lab', version: '0.6.1', baseUrl: 'https://mon.example.com' });
  });

  it('loads tokens from secure storage when they are not cached', async () => {
    await saveTokens('hx', { token: 'ovp_mob_x', widgetToken: 'ovp_wgt_x' });
    expect(await getHubToken('hx')).toBe('ovp_mob_x');
    expect(await getHubToken('nope')).toBeNull();
  });
});

// A 401 for a token the hub no longer uses must not end the newer session
// (p4-02 preflight C1).
describe('signOutHub with the failed token', () => {
  it('signs out when the failed token is the current one', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com', 'a'));
    const pending = useHubs.getState().signOutHub(hub.id, mobileToken('a'));
    expect(record(hub.id)?.signedOut).toBe(true);
    await pending;
    expect(await loadTokens(hub.id)).toBeNull();
  });

  it('ignores a late 401 for the token of an earlier session', async () => {
    const first = await useHubs.getState().addHub(newHub('https://mon.example.com', 'a'));
    await useHubs.getState().signOutHub(first.id, mobileToken('a'));
    await useHubs.getState().addHub(newHub('https://mon.example.com', 'b'));

    await useHubs.getState().signOutHub(first.id, mobileToken('a'));

    expect(record(first.id)?.signedOut).toBe(false);
    expect(await getHubToken(first.id)).toBe(mobileToken('b'));
    expect(await loadTokens(first.id)).toEqual(newHub('x', 'b').tokens);
  });

  it('ignores a 401 for the old token that arrives while the address is re-added', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com', 'a'));

    const adding = useHubs.getState().addHub(newHub('https://mon.example.com', 'b'));
    const late = useHubs.getState().signOutHub(hub.id, mobileToken('a'));
    await Promise.all([adding, late]);

    expect(record(hub.id)?.signedOut).toBe(false);
    expect(await getHubToken(hub.id)).toBe(mobileToken('b'));
    expect(await loadTokens(hub.id)).toEqual(newHub('x', 'b').tokens);
  });

  it('compares with secure storage when the token is not cached', async () => {
    useHubs.setState({ hubs: [hubRecord('h1')], activeHubId: 'h1' });
    await saveTokens('h1', newHub('x', 'c').tokens);

    await useHubs.getState().signOutHub('h1', mobileToken('a'));
    expect(record('h1')?.signedOut).toBe(false);
    expect(await getHubToken('h1')).toBe(mobileToken('c'));

    await useHubs.getState().signOutHub('h1', mobileToken('c'));
    expect(record('h1')?.signedOut).toBe(true);
    expect(await loadTokens('h1')).toBeNull();
  });

  it('signs out a hub whose tokens are missing', async () => {
    useHubs.setState({ hubs: [hubRecord('h1')], activeHubId: 'h1' });
    await useHubs.getState().signOutHub('h1', mobileToken('a'));
    expect(record('h1')?.signedOut).toBe(true);
  });
});

describe('token cache', () => {
  it('does not bring tokens back when a read overlaps a sign-out', async () => {
    useHubs.setState({ hubs: [hubRecord('h1')], activeHubId: 'h1' });
    await saveTokens('h1', newHub('x', 'a').tokens);

    const read = getHubTokens('h1');
    await useHubs.getState().signOutHub('h1');
    await read;

    expect(await getHubToken('h1')).toBeNull();
  });

  it('does not let an older read replace newer tokens', async () => {
    useHubs.setState({ hubs: [hubRecord('h1', true)], activeHubId: 'h1' });
    await saveTokens('h1', newHub('x', 'a').tokens);

    const read = getHubTokens('h1');
    await useHubs.getState().addHub(newHub('https://h1.example.com', 'b'));
    expect(await read).toEqual(newHub('x', 'b').tokens);
    expect(await getHubToken('h1')).toBe(mobileToken('b'));
  });
});

describe('signOutHub results and failures', () => {
  const secureStore = () => jest.requireMock('expo-secure-store') as { getItemAsync: jest.Mock; deleteItemAsync: jest.Mock };

  it('resolves to whether it signed the hub out', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com', 'a'));
    await expect(useHubs.getState().signOutHub(hub.id, mobileToken('b'))).resolves.toBe(false);
    await expect(useHubs.getState().signOutHub(hub.id, mobileToken('a'))).resolves.toBe(true);
    await expect(useHubs.getState().signOutHub(hub.id)).resolves.toBe(false);
  });

  it('signs out when secure storage cannot be read to compare the token', async () => {
    useHubs.setState({ hubs: [hubRecord('h1')], activeHubId: 'h1' });
    secureStore().getItemAsync.mockRejectedValueOnce(new Error('keystore'));
    await expect(useHubs.getState().signOutHub('h1', mobileToken('a'))).resolves.toBe(true);
    expect(record('h1')?.signedOut).toBe(true);
  });

  it('never rejects when deleting the tokens fails', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    secureStore().deleteItemAsync.mockRejectedValueOnce(new Error('keystore'));
    await expect(useHubs.getState().signOutHub(hub.id)).resolves.toBe(true);
    expect(record(hub.id)?.signedOut).toBe(true);
  });
});

// A record can outlive its tokens, e.g. when Android backup restores
// AsyncStorage on a new phone but not secure storage (review I1).
describe('getSessionToken', () => {
  it('returns the token of a signed-in hub', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com', 'a'));
    expect(await getSessionToken(hub.id)).toBe(mobileToken('a'));
    expect(record(hub.id)?.signedOut).toBe(false);
  });

  it('signs out a signed-in hub that has no token', async () => {
    useHubs.setState({ hubs: [hubRecord('h1')], activeHubId: 'h1' });
    expect(await getSessionToken('h1')).toBeNull();
    expect(record('h1')?.signedOut).toBe(true);
  });

  it('returns null for unknown hubs', async () => {
    expect(await getSessionToken('missing')).toBeNull();
    expect(useHubs.getState().hubs).toEqual([]);
  });
});
