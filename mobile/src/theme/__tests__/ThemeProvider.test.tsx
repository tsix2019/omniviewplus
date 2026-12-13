import AsyncStorage from '@react-native-async-storage/async-storage';
import { act, render, screen } from '@testing-library/react-native';
import { Text } from 'react-native';

import { __resetPrefsForTests, usePrefs } from '@/stores/prefs';

import { nativeScheme, resolveScheme, ThemeProvider, useTheme } from '../ThemeProvider';
import { palettes } from '../tokens';

function Probe() {
  const theme = useTheme();
  return <Text testID="probe">{`${theme.scheme} ${theme.colors.background}`}</Text>;
}

let setScheme: jest.SpyInstance;

beforeEach(async () => {
  __resetPrefsForTests();
  await AsyncStorage.clear();
  setScheme = jest.spyOn(nativeScheme, 'set').mockImplementation(() => {});
});

afterEach(() => {
  setScheme.mockRestore();
});

describe('resolveScheme', () => {
  it('follows the system only in system mode', () => {
    expect(resolveScheme('system', 'dark')).toBe('dark');
    expect(resolveScheme('system', 'light')).toBe('light');
    expect(resolveScheme('system', null)).toBe('light');
    expect(resolveScheme('system', undefined)).toBe('light');
    expect(resolveScheme('light', 'dark')).toBe('light');
    expect(resolveScheme('dark', 'light')).toBe('dark');
  });
});

describe('ThemeProvider', () => {
  it('uses the explicit mode', async () => {
    await render(
      <ThemeProvider mode="dark">
        <Probe />
      </ThemeProvider>,
    );
    expect(screen.getByTestId('probe')).toHaveTextContent(`dark ${palettes.dark.background}`);
    expect(setScheme).toHaveBeenCalledWith('dark');
  });

  it('follows the stored preference and tells the native side', async () => {
    await render(
      <ThemeProvider>
        <Probe />
      </ThemeProvider>,
    );
    expect(setScheme).toHaveBeenLastCalledWith('auto');

    await act(async () => {
      usePrefs.getState().setThemeMode('dark');
    });
    expect(screen.getByTestId('probe')).toHaveTextContent(`dark ${palettes.dark.background}`);
    expect(setScheme).toHaveBeenLastCalledWith('dark');

    await act(async () => {
      usePrefs.getState().setThemeMode('light');
    });
    expect(screen.getByTestId('probe')).toHaveTextContent(`light ${palettes.light.background}`);
    expect(setScheme).toHaveBeenLastCalledWith('light');
  });

  it('defaults to light outside a provider', async () => {
    await render(<Probe />);
    expect(screen.getByTestId('probe')).toHaveTextContent(`light ${palettes.light.background}`);
  });
});
