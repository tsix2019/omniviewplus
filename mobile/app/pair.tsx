import { Redirect, useLocalSearchParams } from 'expo-router';

import { routes } from '@/navigation/routes';

function first(value: string | string[] | undefined): string | undefined {
  return Array.isArray(value) ? value[0] : value;
}

/**
 * Entry for ovp://pair?u=…&c=…&k=… links. Only u, c and k are passed on; the
 * pairing screen validates them and asks the user before pairing.
 */
export default function PairLink() {
  const search = useLocalSearchParams();
  const params: Record<string, string> = {};
  for (const name of ['u', 'c', 'k'] as const) {
    const value = first(search[name]);
    if (value) params[name] = value;
  }
  return <Redirect href={{ pathname: routes.connectPair, params }} />;
}
