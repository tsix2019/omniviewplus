import * as SecureStore from 'expo-secure-store';

export interface HubTokens {
  /** ovp_mob_… — acts as the user. */
  token: string;
  /** ovp_wgt_… — may only read the mobile summary. */
  widgetToken: string;
}

// Readable after the first unlock so background work (widgets, push handling)
// can use the tokens while the phone is locked.
const OPTIONS: SecureStore.SecureStoreOptions = {
  keychainAccessible: SecureStore.AFTER_FIRST_UNLOCK,
};

/** SecureStore keys may only contain letters, digits, ".", "-" and "_". */
export function tokenKey(hubId: string): string {
  return `ovp.hub.${hubId}`;
}

export async function saveTokens(hubId: string, tokens: HubTokens): Promise<void> {
  await SecureStore.setItemAsync(tokenKey(hubId), JSON.stringify(tokens), OPTIONS);
}

export async function loadTokens(hubId: string): Promise<HubTokens | null> {
  const raw = await SecureStore.getItemAsync(tokenKey(hubId), OPTIONS);
  if (!raw) return null;
  try {
    const value = JSON.parse(raw) as { token?: unknown; widgetToken?: unknown };
    if (typeof value.token === 'string' && typeof value.widgetToken === 'string') {
      return { token: value.token, widgetToken: value.widgetToken };
    }
  } catch {
    // Corrupted entry: treat it as missing.
  }
  return null;
}

export async function deleteTokens(hubId: string): Promise<void> {
  await SecureStore.deleteItemAsync(tokenKey(hubId), OPTIONS);
}
