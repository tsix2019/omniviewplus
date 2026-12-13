import { newHub, resetStores } from '@/test/fixtures';
import { useHubs } from '@/stores/hubs';

import { buildContactMail, contactAuthor, contactDetails, contactInfo, MAIL_SUBJECT, type ContactDeps } from '../contact';

const INFO = { appVersion: '1.2.3', channel: 'direct' as const, os: 'Android', osVersion: 'API 35', model: 'Pixel 9' };

function deps(over: Partial<ContactDeps> = {}): ContactDeps {
  return { openUrl: jest.fn(async () => undefined), copy: jest.fn(async () => undefined), notify: jest.fn(), ...over };
}

beforeEach(async () => {
  await resetStores();
});

describe('contact the author', () => {
  it('writes to the project address with a fixed subject', () => {
    const mail = buildContactMail(INFO);
    expect(mail.to).toBe('tsix2019@gmail.com');
    expect(mail.subject).toBe('[OmniViewPlus App] ');
    expect(MAIL_SUBJECT).toBe('[OmniViewPlus App] ');
    expect(mail.body).toContain('App: 1.2.3 (direct)');
    expect(mail.body).toContain('System: Android API 35');
    expect(mail.body).toContain('Device: Pixel 9');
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
});
