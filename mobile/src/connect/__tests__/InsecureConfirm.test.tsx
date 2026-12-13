import { fireEvent, screen } from '@testing-library/react-native';

import { renderWithProviders } from '@/test/render';

import { InsecureConfirm } from '../InsecureConfirm';

describe('InsecureConfirm', () => {
  it('warns and toggles the confirmation', async () => {
    const onChange = jest.fn();
    await renderWithProviders(<InsecureConfirm value={false} onChange={onChange} />);
    expect(screen.getByText('Unencrypted connection')).toBeOnTheScreen();
    const box = screen.getByRole('checkbox', { name: 'I understand, continue without encryption' });
    expect(box).not.toBeChecked();
    await fireEvent.press(box);
    expect(onChange).toHaveBeenCalledWith(true);
  });

  it('shows the checked state', async () => {
    const onChange = jest.fn();
    await renderWithProviders(<InsecureConfirm value onChange={onChange} />);
    expect(screen.getByRole('checkbox')).toBeChecked();
    await fireEvent.press(screen.getByRole('checkbox'));
    expect(onChange).toHaveBeenCalledWith(false);
  });
});
