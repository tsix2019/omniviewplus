import { Stack } from 'expo-router';

import { useStackScreenOptions } from './stackColors';

export interface TabStackProps {
  /** Large title of the tab's first screen. */
  title: string;
}

/** The stack inside one tab: native header with a large title on the tab's index screen. */
export function TabStack({ title }: TabStackProps) {
  const screenOptions = useStackScreenOptions();
  return (
    <Stack screenOptions={screenOptions}>
      <Stack.Screen name="index" options={{ title, headerLargeTitleEnabled: true }} />
    </Stack>
  );
}
