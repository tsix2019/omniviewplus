import { act, fireEvent, screen, waitFor } from '@testing-library/react-native';

import { ApiError } from '@/api/errors';
import { renderWithProviders } from '@/test/render';

import ManualScreen, { normalizeSecondFactor } from '../ManualScreen';

jest.mock('expo-router', () => ({
  router: { push: jest.fn(), replace: jest.fn(), dismissTo: jest.fn(), back: jest.fn() },
}));
jest.mock('@/connect/actions', () => ({
  connectWithCode: jest.fn(),
  connectWithScan: jest.fn(),
  connectWithPassword: jest.fn(),
}));

const { router } = jest.requireMock('expo-router') as { router: Record<'dismissTo', jest.Mock> };
const actions = jest.requireMock('@/connect/actions') as {
  connectWithCode: jest.Mock;
  connectWithScan: jest.Mock;
  connectWithPassword: jest.Mock;
};

const DONE = { hub: { id: 'h1' }, revoke: { outcome: 'no_session', error: null } };

async function typeInto(label: string, text: string) {
  await fireEvent.changeText(screen.getByLabelText(label), text);
}

describe('ManualScreen', () => {
  it('requires an address', async () => {
    await renderWithProviders(<ManualScreen />);
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    expect(screen.getByText('Enter the server address.')).toBeOnTheScreen();
    expect(actions.connectWithCode).not.toHaveBeenCalled();
  });

  it('checks the pairing code', async () => {
    await renderWithProviders(<ManualScreen />);
    await typeInto('Server address', 'hub.example.com');
    await typeInto('Pairing code', '1234');
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    expect(screen.getByText('The pairing code has 8 digits.')).toBeOnTheScreen();
    expect(actions.connectWithCode).not.toHaveBeenCalled();
  });

  it('pairs with a code, without a key, and opens the tabs', async () => {
    actions.connectWithCode.mockResolvedValueOnce(DONE);
    await renderWithProviders(<ManualScreen />);
    await typeInto('Server address', 'hub.example.com/');
    await typeInto('Pairing code', '1234-5678');
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    await waitFor(() => expect(router.dismissTo).toHaveBeenCalledWith('/overview'));
    expect(actions.connectWithCode).toHaveBeenCalledWith('https://hub.example.com', '12345678');
    expect(actions.connectWithScan).not.toHaveBeenCalled();
  });

  it('asks for confirmation before using http', async () => {
    actions.connectWithCode.mockResolvedValueOnce(DONE);
    await renderWithProviders(<ManualScreen />);
    await typeInto('Server address', 'http://192.168.1.10:4399');
    await typeInto('Pairing code', '12345678');
    expect(screen.getByText('Unencrypted connection')).toBeOnTheScreen();
    expect(screen.getByRole('button', { name: 'Pair' })).toBeDisabled();

    await fireEvent.press(screen.getByRole('checkbox', { name: 'I understand, continue without encryption' }));
    expect(screen.getByRole('button', { name: 'Pair' })).toBeEnabled();

    // Changing the address asks again.
    await typeInto('Server address', 'http://192.168.1.11:4399');
    expect(screen.getByRole('button', { name: 'Pair' })).toBeDisabled();
    await fireEvent.press(screen.getByRole('checkbox', { name: 'I understand, continue without encryption' }));

    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    await waitFor(() => expect(actions.connectWithCode).toHaveBeenCalledWith('http://192.168.1.11:4399', '12345678'));
  });

  it('requires user name and password', async () => {
    await renderWithProviders(<ManualScreen />);
    await typeInto('Server address', 'hub.example.com');
    await fireEvent.press(screen.getByRole('radio', { name: 'Use a password' }));
    await fireEvent.press(screen.getByRole('button', { name: 'Sign in' }));
    expect(screen.getAllByText('This field is required.')).toHaveLength(2);
    expect(actions.connectWithPassword).not.toHaveBeenCalled();
  });

  it('signs in and asks for the TOTP code when the account needs it', async () => {
    actions.connectWithPassword
      .mockRejectedValueOnce(new ApiError({ kind: 'http', status: 401, code: 'totp_required' }))
      .mockResolvedValueOnce(DONE);
    await renderWithProviders(<ManualScreen />);
    await typeInto('Server address', 'hub.example.com');
    await fireEvent.press(screen.getByRole('radio', { name: 'Use a password' }));
    await typeInto('Username', 'admin');
    await typeInto('Password', 'pw');
    await fireEvent.press(screen.getByRole('button', { name: 'Sign in' }));

    expect(await screen.findByText('Enter your two-step verification code.')).toBeOnTheScreen();
    await typeInto('Two-step verification code', '123456');
    await fireEvent.press(screen.getByRole('button', { name: 'Sign in' }));

    await waitFor(() => expect(router.dismissTo).toHaveBeenCalledWith('/overview'));
    expect(actions.connectWithPassword).toHaveBeenLastCalledWith('https://hub.example.com', {
      username: 'admin',
      password: 'pw',
      totp: '123456',
    });
  });

  it('shows why signing in failed', async () => {
    actions.connectWithPassword.mockRejectedValueOnce(
      new ApiError({ kind: 'http', status: 401, code: 'invalid_credentials' }),
    );
    await renderWithProviders(<ManualScreen />);
    await typeInto('Server address', 'hub.example.com');
    await fireEvent.press(screen.getByRole('radio', { name: 'Use a password' }));
    await typeInto('Username', 'admin');
    await typeInto('Password', 'wrong');
    await fireEvent.press(screen.getByRole('button', { name: 'Sign in' }));
    expect(await screen.findByText('Wrong username or password.')).toBeOnTheScreen();
    expect(router.dismissTo).not.toHaveBeenCalled();
  });

  it('explains hub-side limits on adding phones in the app’s own words', async () => {
    actions.connectWithPassword.mockRejectedValueOnce(
      new ApiError({
        kind: 'http',
        status: 403,
        code: 'password_login_disabled',
        message: 'password sign-in is disabled; use single sign-on',
      }),
    );
    actions.connectWithCode.mockRejectedValueOnce(
      new ApiError({ kind: 'http', status: 409, code: 'too_many_devices' }),
    );
    await renderWithProviders(<ManualScreen />);
    await typeInto('Server address', 'hub.example.com');
    await typeInto('Pairing code', '12345678');
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    expect(await screen.findByText(/maximum of 20 phones/)).toBeOnTheScreen();

    await fireEvent.press(screen.getByRole('radio', { name: 'Use a password' }));
    await typeInto('Username', 'viewer');
    await typeInto('Password', 'pw');
    await fireEvent.press(screen.getByRole('button', { name: 'Sign in' }));
    expect(await screen.findByText(/Password sign-in is limited to administrators/)).toBeOnTheScreen();
    expect(screen.queryByText(/single sign-on;/)).toBeNull();
  });

  it('shows the lockout time and blocks signing in until it has passed', async () => {
    actions.connectWithPassword.mockRejectedValueOnce(
      new ApiError({ kind: 'http', status: 429, code: 'locked', retryAfter: 600 }),
    );
    await renderWithProviders(<ManualScreen />);
    await typeInto('Server address', 'hub.example.com');
    await fireEvent.press(screen.getByRole('radio', { name: 'Use a password' }));
    await typeInto('Username', 'admin');
    await typeInto('Password', 'pw');
    await fireEvent.press(screen.getByRole('button', { name: 'Sign in' }));
    expect(await screen.findByText('Too many failed sign-in attempts. Try again in 10 minutes.')).toBeOnTheScreen();
    expect(screen.getByRole('button', { name: 'Sign in' })).toBeDisabled();

    // A sign-in lockout does not block pairing, and its message comes back with the password form.
    await fireEvent.press(screen.getByRole('radio', { name: 'Use a pairing code' }));
    expect(screen.queryByText(/Too many failed sign-in attempts/)).toBeNull();
    expect(screen.getByRole('button', { name: 'Pair' })).toBeEnabled();
    await fireEvent.press(screen.getByRole('radio', { name: 'Use a password' }));
    expect(screen.getByText('Too many failed sign-in attempts. Try again in 10 minutes.')).toBeOnTheScreen();
    expect(screen.getByRole('button', { name: 'Sign in' })).toBeDisabled();
  });

  it('allows submitting again once Retry-After has passed', async () => {
    jest.useFakeTimers();
    actions.connectWithCode
      .mockRejectedValueOnce(new ApiError({ kind: 'http', status: 429, code: 'rate_limited', retryAfter: 1 }))
      .mockResolvedValueOnce(DONE);
    await renderWithProviders(<ManualScreen />);
    await typeInto('Server address', 'hub.example.com');
    await typeInto('Pairing code', '12345678');
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    expect(await screen.findByText('Too many attempts. Wait a moment and try again.')).toBeOnTheScreen();
    expect(screen.getByRole('button', { name: 'Pair' })).toBeDisabled();
    await act(async () => {
      jest.advanceTimersByTime(999);
    });
    expect(screen.getByRole('button', { name: 'Pair' })).toBeDisabled();
    await act(async () => {
      jest.advanceTimersByTime(1);
    });
    expect(screen.getByRole('button', { name: 'Pair' })).toBeEnabled();
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    await waitFor(() => expect(router.dismissTo).toHaveBeenCalledWith('/overview'));
    jest.useRealTimers();
  });

  it('tells the user to revoke the old pairing when the hub could not be told', async () => {
    // error is null when the phone could not even read its old token.
    actions.connectWithCode.mockResolvedValueOnce({ hub: { id: 'h1' }, revoke: { outcome: 'failed', error: null } });
    await renderWithProviders(<ManualScreen />);
    await typeInto('Server address', 'hub.example.com');
    await typeInto('Pairing code', '12345678');
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    expect(await screen.findByText('The previous pairing is still active')).toBeOnTheScreen();
    expect(screen.getByText(/revoke the older entry for this phone/)).toBeOnTheScreen();
    expect(router.dismissTo).not.toHaveBeenCalled();
    await fireEvent.press(screen.getByRole('button', { name: 'Continue' }));
    expect(router.dismissTo).toHaveBeenCalledWith('/overview');
  });
  it('accepts a recovery code in the two-step field and sends it as the hub stores it', async () => {
    actions.connectWithPassword
      .mockRejectedValueOnce(new ApiError({ kind: 'http', status: 401, code: 'totp_required' }))
      .mockResolvedValueOnce(DONE);
    await renderWithProviders(<ManualScreen />);
    await typeInto('Server address', 'hub.example.com');
    await fireEvent.press(screen.getByRole('radio', { name: 'Use a password' }));
    await typeInto('Username', 'admin');
    await typeInto('Password', 'pw');
    await fireEvent.press(screen.getByRole('button', { name: 'Sign in' }));
    await screen.findByText('Enter your two-step verification code.');

    // A recovery code has letters: the field must not be a number pad.
    const field = screen.getByLabelText('Two-step verification code');
    expect(field.props.keyboardType).not.toBe('number-pad');
    expect(field.props.autoCapitalize).toBe('none');
    expect(field.props.autoCorrect).toBe(false);
    expect(field.props.maxLength).toBe(11);
    expect(screen.getByText(/or a recovery code/)).toBeOnTheScreen();

    await typeInto('Two-step verification code', 'ABCDE-FGH23');
    await fireEvent.press(screen.getByRole('button', { name: 'Sign in' }));
    await waitFor(() => expect(router.dismissTo).toHaveBeenCalledWith('/overview'));
    expect(actions.connectWithPassword).toHaveBeenLastCalledWith('https://hub.example.com', {
      username: 'admin',
      password: 'pw',
      totp: 'abcde-fgh23',
    });
  });

  it('refuses a two-step entry that is neither a 6-digit code nor a recovery code', async () => {
    actions.connectWithPassword.mockRejectedValueOnce(new ApiError({ kind: 'http', status: 401, code: 'totp_required' }));
    await renderWithProviders(<ManualScreen />);
    await typeInto('Server address', 'hub.example.com');
    await fireEvent.press(screen.getByRole('radio', { name: 'Use a password' }));
    await typeInto('Username', 'admin');
    await typeInto('Password', 'pw');
    await fireEvent.press(screen.getByRole('button', { name: 'Sign in' }));
    await screen.findByText('Enter your two-step verification code.');
    expect(actions.connectWithPassword).toHaveBeenCalledTimes(1);

    await typeInto('Two-step verification code', '12345');
    await fireEvent.press(screen.getByRole('button', { name: 'Sign in' }));
    expect(screen.getByText('Enter the 6-digit code or a recovery code such as abcde-fghij.')).toBeOnTheScreen();
    expect(actions.connectWithPassword).toHaveBeenCalledTimes(1);
  });
});

describe('normalizeSecondFactor', () => {
  // The hub (hub/auth): a TOTP code is exactly 6 digits after trimming; a
  // recovery code is compared trimmed and lower-cased, and is issued as
  // "xxxxx-xxxxx" in lower-case base32 (a-z, 2-7).
  it.each([
    ['123456', '123456'],
    [' 012345 ', '012345'],
    ['abcde-fgh23', 'abcde-fgh23'],
    ['ABCDE-FGH23', 'abcde-fgh23'],
    ['  qrstu-vwxyz\n', 'qrstu-vwxyz'],
    ['22222-77777', '22222-77777'],
  ])('accepts %j as %j', (input, want) => {
    expect(normalizeSecondFactor(input)).toBe(want);
  });

  it.each([
    '',
    '12345',
    '1234567',
    '12345678',
    '123 456',
    'abcdefghij',
    'abcde fghij',
    'abcde-fghi1',
    'abcde-fgh80',
    'abcd-efghij',
    'abcde-fghijk',
    '１２３４５６',
  ])('refuses %j', (input) => {
    expect(normalizeSecondFactor(input)).toBeNull();
  });
});
