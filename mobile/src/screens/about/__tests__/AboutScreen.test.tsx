import { fireEvent, screen, waitFor } from '@testing-library/react-native';
import { useState } from 'react';
import { AccessibilityInfo } from 'react-native';

import { featuresFor } from '@/config/features';
import { __resetLockForTests } from '@/security/lockStore';
import { usePrefs } from '@/stores/prefs';
import { resetStores } from '@/test/fixtures';
import { renderWithProviders } from '@/test/render';
import type { ApkOffer, CheckResult, PageOffer } from '@/update/check';
import type { Updater, UpdaterState } from '@/update/useUpdater';

import AboutScreen, { AboutView, type AboutViewProps } from '../AboutScreen';

const OFFER: ApkOffer = {
  kind: 'apk',
  version: '1.3.0',
  pageUrl: 'https://github.com/tsix2019/omniviewplus/releases/tag/v1.3.0',
  notes: '',
  apkName: 'OmniViewPlus_1.3.0_android.apk',
  apkUrl: 'https://github.com/dl/app.apk',
  apkSize: 8,
  sha256: 'a'.repeat(64),
};

const PAGE: PageOffer = { kind: 'page', version: '1.3.0', pageUrl: OFFER.pageUrl, notes: '' };

const RELEASES = 'https://github.com/tsix2019/omniviewplus/releases';

function updater(state: UpdaterState = { phase: 'idle' }): Updater {
  return { state, check: jest.fn(async () => undefined), install: jest.fn(async () => undefined) };
}

function props(over: Partial<AboutViewProps> = {}): AboutViewProps {
  return {
    features: featuresFor('direct'),
    channel: 'direct',
    appVersion: '1.2.3',
    hubVersion: '1.2.0',
    storeUrl: '',
    releasesUrl: RELEASES,
    donateLinks: [{ label: 'GitHub Sponsors', url: 'https://github.com/sponsors/example' }],
    language: 'en',
    updater: updater(),
    updatePrefs: { autoCheck: true, mirror: '', latestVersion: null, setAutoCheck: jest.fn(), setMirror: jest.fn() },
    contactDetails: ['App: 1.2.3 (direct)', 'System: Android API 35', 'Device: Pixel 9'],
    onContact: jest.fn(),
    openUrl: jest.fn(),
    ...over,
  };
}

beforeEach(async () => {
  await resetStores();
  __resetLockForTests();
});

afterEach(() => {
  jest.restoreAllMocks();
});

/** AboutView with an updater whose check goes through 'checking' to the given result. */
function CheckingHarness({ base, result }: { base: AboutViewProps; result: CheckResult }) {
  const [state, setState] = useState<UpdaterState>({ phase: 'idle' });
  const u: Updater = {
    state,
    check: async () => {
      setState({ phase: 'checking' });
      await Promise.resolve();
      setState({ phase: 'result', result });
    },
    install: async () => undefined,
  };
  return <AboutView {...base} updater={u} />;
}

describe('AboutView in the direct channel', () => {
  it('has the update check, contact and donation links', async () => {
    await renderWithProviders(<AboutView {...props()} />, { language: 'en' });
    expect(screen.getByText('1.2.3')).toBeOnTheScreen();
    expect(screen.getByText('Direct download')).toBeOnTheScreen();
    expect(screen.getByText('1.2.0')).toBeOnTheScreen();
    expect(screen.getByTestId('about-update')).toBeOnTheScreen();
    expect(screen.getByTestId('about-check-update')).toBeOnTheScreen();
    expect(screen.getByTestId('about-donate')).toBeOnTheScreen();
    expect(screen.getByTestId('about-contact')).toBeOnTheScreen();
    expect(screen.queryByTestId('about-store')).toBeNull();
  });

  it('says when there is no server', async () => {
    await renderWithProviders(<AboutView {...props({ hubVersion: null })} />, { language: 'en' });
    expect(screen.getByText('No server')).toBeOnTheScreen();
  });

  it('checks for updates on request and shows the last known version', async () => {
    const u = updater();
    const p = props({ updater: u });
    p.updatePrefs.latestVersion = '1.2.9';
    await renderWithProviders(<AboutView {...p} />, { language: 'en' });
    expect(screen.getByText('1.2.9')).toBeOnTheScreen();
    await fireEvent.press(screen.getByTestId('about-check-update'));
    expect(u.check).toHaveBeenCalledTimes(1);
  });

  it('offers a verified APK and installs exactly the offer the check produced', async () => {
    const u = updater({ phase: 'result', result: { status: 'available', offer: OFFER } });
    await renderWithProviders(<AboutView {...props({ updater: u })} />, { language: 'en' });
    expect(screen.getByText('Version 1.3.0 is available.')).toBeOnTheScreen();
    await fireEvent.press(screen.getByTestId('about-install'));
    expect(u.install).toHaveBeenCalledTimes(1);
    expect((u.install as jest.Mock).mock.calls[0][0]).toBe(OFFER);
  });

  it('offers only the release page where the app cannot install (iOS)', async () => {
    const u = updater({ phase: 'result', result: { status: 'available', offer: PAGE } });
    const p = props({ updater: u });
    await renderWithProviders(<AboutView {...p} />, { language: 'en' });
    expect(screen.queryByTestId('about-install')).toBeNull();
    await fireEvent.press(screen.getByTestId('about-open-release'));
    expect(p.openUrl).toHaveBeenCalledWith(PAGE.pageUrl);
  });

  it('says when the app is up to date', async () => {
    const u = updater({ phase: 'result', result: { status: 'latest', latestVersion: '1.2.3' } });
    await renderWithProviders(<AboutView {...props({ updater: u })} />, { language: 'en' });
    expect(screen.getByText('You have the latest version.')).toBeOnTheScreen();
  });

  it('explains a failed verification', async () => {
    const u = updater({ phase: 'result', result: { status: 'error', reason: 'bad_signature' } });
    await renderWithProviders(<AboutView {...props({ updater: u })} />, { language: 'en' });
    expect(screen.getByText('The release files failed the signature check. Nothing was downloaded.')).toBeOnTheScreen();
    expect(screen.queryByTestId('about-install')).toBeNull();
    expect(screen.queryByTestId('about-open-release')).toBeNull();
  });

  it('links to the releases page when the build has no release key (amendment)', async () => {
    const u = updater({ phase: 'result', result: { status: 'error', reason: 'no_key' } });
    const p = props({ updater: u });
    await renderWithProviders(<AboutView {...p} />, { language: 'en' });
    expect(
      screen.getByText(
        'This build has no release key, so updates cannot be verified. Download from the release page instead.',
      ),
    ).toBeOnTheScreen();
    expect(screen.queryByTestId('about-install')).toBeNull();
    await fireEvent.press(screen.getByTestId('about-open-release'));
    expect(p.openUrl).toHaveBeenCalledWith(RELEASES);
  });

  it('shows the install progress and hides the buttons meanwhile', async () => {
    const u = updater({ phase: 'installing', offer: OFFER, stage: 'verifying' });
    await renderWithProviders(<AboutView {...props({ updater: u })} />, { language: 'en' });
    expect(screen.getByText('Verifying…')).toBeOnTheScreen();
    expect(screen.queryByTestId('about-install')).toBeNull();
  });

  it('retries the same checked offer after a failed install (review follow-up 4)', async () => {
    const u = updater({ phase: 'installFailed', offer: OFFER, reason: 'download' });
    await renderWithProviders(<AboutView {...props({ updater: u })} />, { language: 'en' });
    await fireEvent.press(screen.getByTestId('about-retry-install'));
    expect(u.install).toHaveBeenCalledTimes(1);
    expect((u.install as jest.Mock).mock.calls[0][0]).toBe(OFFER);
  });

  it('announces a finished check that the banner alone would not read out (review follow-up 3)', async () => {
    const announce = jest.spyOn(AccessibilityInfo, 'announceForAccessibility').mockImplementation(() => undefined);
    const latest: CheckResult = { status: 'latest', latestVersion: '1.2.3' };
    const view = await renderWithProviders(<CheckingHarness base={props()} result={latest} />, { language: 'en' });
    expect(announce).not.toHaveBeenCalled();
    await fireEvent.press(screen.getByTestId('about-check-update'));
    await waitFor(() => expect(announce).toHaveBeenCalledWith('You have the latest version.'));
    await view.unmount();

    announce.mockClear();
    const available: CheckResult = { status: 'available', offer: OFFER };
    await renderWithProviders(<CheckingHarness base={props()} result={available} />, { language: 'en' });
    await fireEvent.press(screen.getByTestId('about-check-update'));
    await waitFor(() => expect(announce).toHaveBeenCalledWith('Version 1.3.0 is available.'));
    expect(announce).toHaveBeenCalledTimes(1);
  });

  it('does not announce while the app lock covers the app', async () => {
    const announce = jest.spyOn(AccessibilityInfo, 'announceForAccessibility').mockImplementation(() => undefined);
    usePrefs.getState().setBiometricLock(true); // cold start: locked
    const latest: CheckResult = { status: 'latest', latestVersion: '1.2.3' };
    await renderWithProviders(<CheckingHarness base={props()} result={latest} />, { language: 'en' });
    await fireEvent.press(screen.getByTestId('about-check-update'));
    await waitFor(() => expect(screen.getByText('You have the latest version.')).toBeOnTheScreen());
    expect(announce).not.toHaveBeenCalled();
  });

  it('does not announce a result that was already there when the page opened', async () => {
    const announce = jest.spyOn(AccessibilityInfo, 'announceForAccessibility').mockImplementation(() => undefined);
    const u = updater({ phase: 'result', result: { status: 'latest', latestVersion: '1.2.3' } });
    await renderWithProviders(<AboutView {...props({ updater: u })} />, { language: 'en' });
    expect(announce).not.toHaveBeenCalled();
  });

  it('explains a failed install and links to the release page', async () => {
    const u = updater({ phase: 'installFailed', offer: OFFER, reason: 'checksum' });
    const p = props({ updater: u });
    await renderWithProviders(<AboutView {...p} />, { language: 'en' });
    expect(screen.getByText('The downloaded file does not match the signed checksum and was deleted.')).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('Open the release page'));
    expect(p.openUrl).toHaveBeenCalledWith(OFFER.pageUrl);
  });

  it('switches the daily check', async () => {
    const p = props();
    await renderWithProviders(<AboutView {...p} />, { language: 'en' });
    await fireEvent(screen.getByRole('switch', { name: 'Check once a day when the app starts' }), 'valueChange', false);
    expect(p.updatePrefs.setAutoCheck).toHaveBeenCalledWith(false);
  });

  it('saves only a valid mirror (amendment: isValidMirror before saving)', async () => {
    const p = props();
    await renderWithProviders(<AboutView {...p} />, { language: 'en' });
    const field = screen.getByLabelText('Download mirror');
    await fireEvent.changeText(field, 'https://user:secret@mirror.example.com/');
    expect(screen.getByText('Enter an http or https address, or leave this empty.')).toBeOnTheScreen();
    await fireEvent(field, 'endEditing');
    await fireEvent(field, 'submitEditing');
    expect(p.updatePrefs.setMirror).not.toHaveBeenCalled();

    await fireEvent.changeText(field, '  https://mirror.example.com/gh/  ');
    expect(screen.queryByText('Enter an http or https address, or leave this empty.')).toBeNull();
    await fireEvent(field, 'endEditing');
    expect(p.updatePrefs.setMirror).toHaveBeenCalledWith('https://mirror.example.com/gh/');

    await fireEvent.changeText(field, '');
    await fireEvent(field, 'endEditing');
    expect(p.updatePrefs.setMirror).toHaveBeenLastCalledWith('');
  });

  it('keeps a valid mirror edit when the user leaves with Back before the field loses focus (review follow-up 2)', async () => {
    const p = props();
    const view = await renderWithProviders(<AboutView {...p} />, { language: 'en' });
    await fireEvent.changeText(screen.getByLabelText('Download mirror'), ' https://mirror.example.com/gh/ ');
    expect(p.updatePrefs.setMirror).not.toHaveBeenCalled();
    await view.unmount(); // Back pops the screen
    expect(p.updatePrefs.setMirror).toHaveBeenCalledTimes(1);
    expect(p.updatePrefs.setMirror).toHaveBeenCalledWith('https://mirror.example.com/gh/');
  });

  it('drops an invalid or unchanged mirror when the user leaves', async () => {
    const p = props();
    p.updatePrefs.mirror = 'https://saved.example.com/';
    const view = await renderWithProviders(<AboutView {...p} />, { language: 'en' });
    await fireEvent.changeText(screen.getByLabelText('Download mirror'), 'https://user:pw@mirror.example.com/');
    await view.unmount();

    const again = await renderWithProviders(<AboutView {...p} />, { language: 'en' });
    await again.unmount();
    expect(p.updatePrefs.setMirror).not.toHaveBeenCalled();
  });

  it('shows what the mail will contain and contacts the author', async () => {
    const p = props();
    await renderWithProviders(<AboutView {...p} />, { language: 'en' });
    expect(screen.getByText('App: 1.2.3 (direct) · System: Android API 35 · Device: Pixel 9')).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('Contact the author'));
    expect(p.onContact).toHaveBeenCalled();
  });

  it('opens the project links', async () => {
    const p = props();
    await renderWithProviders(<AboutView {...p} />, { language: 'en' });
    await fireEvent.press(screen.getByText('Source code on GitHub'));
    await fireEvent.press(screen.getByText('Report a problem'));
    await fireEvent.press(screen.getByText('License'));
    await fireEvent.press(screen.getByText('Privacy policy'));
    await fireEvent.press(screen.getByText('GitHub Sponsors'));
    expect(p.openUrl).toHaveBeenCalledWith('https://github.com/tsix2019/omniviewplus');
    expect(p.openUrl).toHaveBeenCalledWith('https://github.com/tsix2019/omniviewplus/issues');
    expect(p.openUrl).toHaveBeenCalledWith('https://github.com/tsix2019/omniviewplus/blob/main/LICENSE');
    expect(p.openUrl).toHaveBeenCalledWith('https://tsix2019.github.io/omniviewplus/privacy');
    expect(p.openUrl).toHaveBeenCalledWith('https://github.com/sponsors/example');
  });

  it('opens the Chinese site pages in Chinese', async () => {
    const p = props({ language: 'zh-CN' });
    await renderWithProviders(<AboutView {...p} />, { language: 'zh-CN' });
    await fireEvent.press(screen.getByText('官网'));
    await fireEvent.press(screen.getByText('隐私政策'));
    expect(p.openUrl).toHaveBeenCalledWith('https://tsix2019.github.io/omniviewplus/zh/');
    expect(p.openUrl).toHaveBeenCalledWith('https://tsix2019.github.io/omniviewplus/zh/privacy');
  });
});

describe('AboutView in the store channel (acceptance 6)', () => {
  const store = { features: featuresFor('store'), channel: 'store' as const };

  it('has no update entry, no release link and no donation links', async () => {
    await renderWithProviders(<AboutView {...props(store)} />, { language: 'en' });
    expect(screen.getByText('App store')).toBeOnTheScreen();
    expect(screen.queryByTestId('about-update')).toBeNull();
    expect(screen.queryByTestId('about-check-update')).toBeNull();
    expect(screen.queryByText('Check for updates')).toBeNull();
    expect(screen.queryByTestId('about-open-release')).toBeNull();
    expect(screen.queryByText('Open the release page')).toBeNull();
    expect(screen.queryByTestId('about-donate')).toBeNull();
    expect(screen.queryByText('GitHub Sponsors')).toBeNull();
    expect(screen.getByTestId('about-contact')).toBeOnTheScreen();
  });

  it('ignores a stale update result', async () => {
    const u = updater({ phase: 'result', result: { status: 'error', reason: 'no_key' } });
    await renderWithProviders(<AboutView {...props({ ...store, updater: u })} />, { language: 'en' });
    expect(screen.queryByTestId('about-open-release')).toBeNull();
    expect(screen.queryByTestId('about-install')).toBeNull();
  });

  it('hides the store button while there is no listing', async () => {
    await renderWithProviders(<AboutView {...props(store)} />, { language: 'en' });
    expect(screen.queryByTestId('about-store')).toBeNull();
  });

  it('shows the store button once a listing exists', async () => {
    const p = props({ ...store, storeUrl: 'https://play.google.com/store/apps/details?id=com.tsix2019.omniviewplus' });
    await renderWithProviders(<AboutView {...p} />, { language: 'en' });
    await fireEvent.press(screen.getByTestId('about-store'));
    expect(p.openUrl).toHaveBeenCalledWith('https://play.google.com/store/apps/details?id=com.tsix2019.omniviewplus');
  });
});

describe('AboutScreen', () => {
  it('reads the build, the stores and the channel links', async () => {
    await renderWithProviders(<AboutScreen />, { language: 'en' });
    expect(screen.getByText('0.0.0-test')).toBeOnTheScreen();
    expect(screen.getByText('Direct download')).toBeOnTheScreen();
    expect(screen.getByText('No server')).toBeOnTheScreen();
    expect(screen.getByText('Not checked yet')).toBeOnTheScreen();
    expect(screen.getByTestId('about-update')).toBeOnTheScreen();
    // No sponsor links are configured yet.
    expect(screen.queryByTestId('about-donate')).toBeNull();
    expect(screen.getByText(/^App: 0\.0\.0-test \(direct\) · System: .+ · Device: Test Phone$/)).toBeOnTheScreen();
  });
});
