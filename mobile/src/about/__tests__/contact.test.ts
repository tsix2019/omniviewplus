import { Alert } from 'react-native';

import { __resetLockForTests, useLock } from '@/security/lockStore';
import { useHubs } from '@/stores/hubs';
import { usePrefs } from '@/stores/prefs';
import { newHub, resetStores } from '@/test/fixtures';

import {
  buildContactMail,
  contactAuthor,
  contactDetails,
  contactInfo,
  defaultContactDeps,
  MAIL_SUBJECT,
  type ContactDeps,
} from '../contact';

const INFO = { appVersion: '1.2.3', channel: 'direct' as const, os: 'Android', osVersion: 'API 35', model: 'Pixel 9' };

function deps(over: Partial<ContactDeps> = {}): ContactDeps {
  return { openUrl: jest.fn(async () => undefined), copy: jest.fn(async () => undefined), notify: jest.fn(), ...over };
}

beforeEach(async () => {
  await resetStores();
  __resetLockForTests();
});

afterEach(() => {
  jest.restoreAllMocks();
});

async function flush(): Promise<void> {
  for (let i = 0; i < 5; i++) await Promise.resolve();
}

describe('contact the author', () => {
  it('writes to the project address with a fixed subject', () => {
    const mail = buildContactMail(INFO);
    expect(mail.to).toBe('tsix2019@gmail.com');
    expect(mail.subject).toBe('[OmniViewPlus App] ');
    expect(MAIL_SUBJECT).toBe('[OmniViewPlus App] ');
    // The whole body: room to write, a separator and the three details, nothing else.
    expect(mail.body).toBe('\n\n---\nApp: 1.2.3 (direct)\nSystem: Android API 35\nDevice: Pixel 9\n');
    expect(mail.url).toBe(
      `mailto:tsix2019@gmail.com?subject=${encodeURIComponent('[OmniViewPlus App] ')}&body=${encodeURIComponent(mail.body)}`,
    );
  });

  it('puts exactly the details the about page shows into the mail', () => {
    const details = contactDetails(INFO);
    expect(details).toEqual(['App: 1.2.3 (direct)', 'System: Android API 35', 'Device: Pixel 9']);
    for (const line of details) expect(buildContactMail(INFO).body).toContain(line);
  });

  it('never includes a server address or a token (acceptance 7)', async () => {
    await useHubs.getState().addHub({ ...newHub('https://mon.example.com', 'x'), name: 'home' });
    const mail = buildContactMail(contactInfo());
    for (const text of [mail.body, mail.url]) {
      expect(text).not.toContain('mon.example.com');
      expect(text).not.toContain('ovp_mob_');
      expect(text).not.toContain('ovp_wgt_');
      expect(text).not.toContain('admin');
      expect(text).not.toContain('home');
    }
  });

  it('describes the build and the phone only', () => {
    expect(contactInfo()).toEqual({
      appVersion: '0.0.0-test',
      channel: 'direct',
      os: expect.stringMatching(/^(iOS|Android)$/),
      osVersion: expect.any(String),
      model: 'Test Phone',
    });
  });

  it('copies the address when no mail app can open the link', async () => {
    const d = deps({
      openUrl: jest.fn(async () => {
        throw new Error('no handler');
      }),
    });
    await expect(contactAuthor((key, o) => `${key}${JSON.stringify(o)}`, INFO, d)).resolves.toBe('copied');
    expect(d.copy).toHaveBeenCalledWith('tsix2019@gmail.com');
    expect(d.notify).toHaveBeenCalledWith('about.copied{"email":"tsix2019@gmail.com"}');
  });

  it('still shows the address when it cannot be copied either', async () => {
    const d = deps({
      openUrl: jest.fn(async () => {
        throw new Error('no handler');
      }),
      copy: jest.fn(async () => {
        throw new Error('no clipboard');
      }),
    });
    await expect(contactAuthor((key, o) => `${key}${JSON.stringify(o)}`, INFO, d)).resolves.toBe('shown');
    expect(d.notify).toHaveBeenCalledWith('about.noMail{"email":"tsix2019@gmail.com"}');
  });

  it('opens the mail app when it can', async () => {
    const d = deps();
    await expect(contactAuthor((key) => key, INFO, d)).resolves.toBe('mail');
    expect(d.openUrl).toHaveBeenCalledWith(buildContactMail(INFO).url);
    expect(d.copy).not.toHaveBeenCalled();
    expect(d.notify).not.toHaveBeenCalled();
  });

  it('shows its notice at once while nothing covers the app', async () => {
    const alert = jest.spyOn(Alert, 'alert').mockImplementation(() => undefined);
    defaultContactDeps.notify('copied');
    await flush();
    expect(alert).toHaveBeenCalledWith('OmniViewPlus', 'copied');
  });

  it('holds its notice until the app lock no longer covers the app (P4-h)', async () => {
    const alert = jest.spyOn(Alert, 'alert').mockImplementation(() => undefined);
    usePrefs.getState().setBiometricLock(true); // cold start: locked
    defaultContactDeps.notify('copied');
    await flush();
    expect(alert).not.toHaveBeenCalled();
    useLock.getState().unlock();
    await flush();
    expect(alert).toHaveBeenCalledTimes(1);
    expect(alert).toHaveBeenCalledWith('OmniViewPlus', 'copied');
  });
});
