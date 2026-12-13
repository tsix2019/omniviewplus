import { Linking } from 'react-native';

/** Opens a web page in the system browser; failures are ignored (nothing else to do). */
export function openExternal(url: string): void {
  if (url === '') return;
  Linking.openURL(url).catch(() => undefined);
}
