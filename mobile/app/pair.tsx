import { Redirect, useLocalSearchParams } from 'expo-router';
import { useState } from 'react';

import { nextArrival, routes } from '@/navigation/routes';

function first(value: string | string[] | undefined): string | undefined {
  return Array.isArray(value) ? value[0] : value;
}

/**
 * Entry for ovp://pair?u=…&c=…&k=… links. Only u, c and k are passed on, with
 * a new arrival id (n) so the pairing screen starts over for every link; it
 * validates the values and asks the user before pairing. Redirect replaces
 * this route, so the link leaves no extra screen behind.
 */
export default function PairLink() {
  const search = useLocalSearchParams();
  const [arrival] = useState(nextArrival);
  const params: Record<string, string> = {};
  for (const name of ['u', 'c', 'k'] as const) {
    const value = first(search[name]);
    if (value) params[name] = value;
  }
  params.n = arrival;
  return <Redirect href={{ pathname: routes.connectPair, params }} />;
}
