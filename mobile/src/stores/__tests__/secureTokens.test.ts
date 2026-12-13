import * as SecureStore from 'expo-secure-store';

import { mobileToken, resetStores, widgetToken } from '@/test/fixtures';

import { deleteTokens, loadTokens, saveTokens, tokenKey } from '../secureTokens';

const TOKENS = { token: mobileToken('a'), widgetToken: widgetToken('b') };

beforeEach(async () => {
  await resetStores();
});

describe('secureTokens', () => {
  it('uses keys that SecureStore accepts', () => {
    expect(tokenKey('h1abc')).toBe('ovp.hub.h1abc');
    expect(tokenKey('h1abc')).toMatch(/^[A-Za-z0-9._-]+$/);
  });

  it('round-trips both tokens', async () => {
    await saveTokens('h1', TOKENS);
    expect(await loadTokens('h1')).toEqual(TOKENS);
    expect(await loadTokens('h2')).toBeNull();
  });

  it('keeps the entry readable after the first unlock', async () => {
    await saveTokens('h1', TOKENS);
    expect(SecureStore.setItemAsync).toHaveBeenCalledWith('ovp.hub.h1', JSON.stringify(TOKENS), {
      keychainAccessible: SecureStore.AFTER_FIRST_UNLOCK,
    });
  });

  it('returns null for a corrupted entry', async () => {
    await SecureStore.setItemAsync('ovp.hub.h1', 'not json');
    expect(await loadTokens('h1')).toBeNull();
    await SecureStore.setItemAsync('ovp.hub.h1', JSON.stringify({ token: 1 }));
    expect(await loadTokens('h1')).toBeNull();
  });

  it('deletes', async () => {
    await saveTokens('h1', TOKENS);
    await deleteTokens('h1');
    expect(await loadTokens('h1')).toBeNull();
  });
});
