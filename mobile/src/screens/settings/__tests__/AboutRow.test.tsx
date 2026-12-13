import { fireEvent, screen } from '@testing-library/react-native';
import { router } from 'expo-router';

import { renderWithProviders } from '@/test/render';

import { AboutRow } from '../AboutRow';

jest.mock('expo-router', () => ({ router: { push: jest.fn() } }));

describe('AboutRow', () => {
  it('opens the about page', async () => {
    await renderWithProviders(<AboutRow />, { language: 'en' });
    expect(screen.getByTestId('about-row')).toBeOnTheScreen();
    expect(screen.getByRole('header', { name: 'About' })).toBeOnTheScreen();
    await fireEvent.press(screen.getAllByText('About').at(-1)!);
    expect(router.push).toHaveBeenCalledWith('/settings/about');
  });
});
