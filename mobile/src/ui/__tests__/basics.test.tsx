import { fireEvent, screen } from '@testing-library/react-native';
import { Text } from 'react-native';

import { renderWithProviders } from '@/test/render';
import { palettes } from '@/theme/tokens';

import { AppText } from '../AppText';
import { Button } from '../Button';
import { Card } from '../Card';
import { ListRow } from '../ListRow';
import { Screen } from '../Screen';
import { StatTile } from '../StatTile';
import { TextField } from '../TextField';

describe('AppText', () => {
  it('applies the tone color and the variant size', async () => {
    await renderWithProviders(
      <AppText tone="danger" variant="title">
        boom
      </AppText>,
      { scheme: 'dark' },
    );
    expect(screen.getByText('boom')).toHaveStyle({ color: palettes.dark.danger, fontSize: 22, fontWeight: '700' });
  });
});

describe('Screen', () => {
  it('scrolls by default and uses the background color', async () => {
    await renderWithProviders(
      <Screen testID="s">
        <Text>body</Text>
      </Screen>,
    );
    expect(screen.getByText('body')).toBeOnTheScreen();
    expect(screen.getByTestId('s')).toHaveStyle({ backgroundColor: palettes.light.background });
  });

  it('can render without scrolling', async () => {
    await renderWithProviders(
      <Screen testID="s" scroll={false} padded={false}>
        <Text>still</Text>
      </Screen>,
    );
    expect(screen.getByTestId('s')).toHaveStyle({ flex: 1, padding: 0 });
  });
});

describe('Card', () => {
  it('is a labelled group when static', async () => {
    await renderWithProviders(
      <Card accessibilityLabel="Status" testID="c">
        <Text>12 online</Text>
      </Card>,
    );
    expect(screen.getByLabelText('Status')).toBeOnTheScreen();
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('is a button when it has onPress', async () => {
    const onPress = jest.fn();
    await renderWithProviders(
      <Card onPress={onPress} accessibilityLabel="Open nas">
        <Text>nas</Text>
      </Card>,
    );
    await fireEvent.press(screen.getByRole('button', { name: 'Open nas' }));
    expect(onPress).toHaveBeenCalledTimes(1);
  });
});

describe('Button', () => {
  it('calls onPress', async () => {
    const onPress = jest.fn();
    await renderWithProviders(<Button label="Pair" onPress={onPress} />);
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    expect(onPress).toHaveBeenCalledTimes(1);
  });

  it('does nothing while disabled', async () => {
    const onPress = jest.fn();
    await renderWithProviders(<Button label="Pair" onPress={onPress} disabled />);
    const button = screen.getByRole('button', { name: 'Pair' });
    expect(button).toBeDisabled();
    await fireEvent.press(button);
    expect(onPress).not.toHaveBeenCalled();
  });

  it('is busy and disabled while loading', async () => {
    await renderWithProviders(<Button label="Sign in" onPress={jest.fn()} loading />);
    const button = screen.getByRole('button', { name: 'Sign in' });
    expect(button).toBeBusy();
    expect(button).toBeDisabled();
  });
});

describe('TextField', () => {
  it('labels the input and reports changes', async () => {
    const onChangeText = jest.fn();
    await renderWithProviders(<TextField label="Server address" helper="For example" onChangeText={onChangeText} />);
    await fireEvent.changeText(screen.getByLabelText('Server address'), 'hub.example.com');
    expect(onChangeText).toHaveBeenCalledWith('hub.example.com');
    expect(screen.getByText('For example')).toBeOnTheScreen();
  });

  it('shows the error instead of the helper', async () => {
    await renderWithProviders(<TextField label="Server address" helper="For example" error="Enter the server address." />);
    expect(screen.getByText('Enter the server address.')).toBeOnTheScreen();
    expect(screen.queryByText('For example')).toBeNull();
  });
});

describe('ListRow', () => {
  it('builds its accessibility label and shows a chevron when pressable', async () => {
    const onPress = jest.fn();
    await renderWithProviders(<ListRow title="Home" subtitle="https://h" value="2" onPress={onPress} />);
    await fireEvent.press(screen.getByRole('button', { name: 'Home, https://h, 2' }));
    expect(onPress).toHaveBeenCalledTimes(1);
    expect(screen.getByText('\u203A')).toBeOnTheScreen();
  });

  it('is not a button without onPress', async () => {
    await renderWithProviders(<ListRow title="Version" value="1.4.0" />);
    expect(screen.queryByRole('button')).toBeNull();
    expect(screen.getByLabelText('Version, 1.4.0')).toBeOnTheScreen();
    expect(screen.queryByText('\u203A')).toBeNull();
  });
});

describe('StatTile', () => {
  it('reads label and value together', async () => {
    await renderWithProviders(<StatTile label="Online" value={12} tone="success" />);
    expect(screen.getByLabelText('Online, 12')).toBeOnTheScreen();
    expect(screen.getByText('12')).toHaveStyle({ color: palettes.light.success });
  });

  it('is a button when it has onPress', async () => {
    const onPress = jest.fn();
    await renderWithProviders(<StatTile label="Offline" value={0} tone="danger" onPress={onPress} />);
    await fireEvent.press(screen.getByRole('button', { name: 'Offline, 0' }));
    expect(onPress).toHaveBeenCalledTimes(1);
  });
});
