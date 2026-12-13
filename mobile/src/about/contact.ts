import * as Clipboard from 'expo-clipboard';
import Constants from 'expo-constants';
import * as Device from 'expo-device';
import { Alert, Linking, Platform } from 'react-native';

import { channel, type Channel } from '@/config/features';
import { meta } from '@/config/meta';
import type { Translate } from '@/push/constants';
import { whenUnobscured } from '@/security/lockState';

export const MAIL_SUBJECT = '[OmniViewPlus App] ';

/** Everything the mail may contain. No hub address, token or monitoring data (acceptance 7). */
export interface ContactInfo {
  appVersion: string;
  channel: Channel;
  os: string;
  osVersion: string;
  model: string;
}

export function contactInfo(): ContactInfo {
  return {
    appVersion: Constants.expoConfig?.version ?? '0.0.0',
    channel,
    os: Platform.OS === 'ios' ? 'iOS' : 'Android',
    osVersion: Platform.OS === 'android' ? `API ${Platform.Version}` : String(Platform.Version),
    model: Device.modelName ?? 'unknown',
  };
}

/**
 * The diagnostic lines of the mail. The about page shows these same lines
 * before the user taps "Contact the author", and the mail app shows them
 * again before anything is sent: nothing leaves the phone by itself.
 */
export function contactDetails(info: ContactInfo): string[] {
  return [
    `App: ${info.appVersion} (${info.channel})`,
    `System: ${info.os} ${info.osVersion}`,
    `Device: ${info.model}`,
  ];
}

export function buildContactMail(info: ContactInfo): { to: string; subject: string; body: string; url: string } {
  const body = ['', '', '---', ...contactDetails(info), ''].join('\n');
  // The only address is the project's public one, from the generated meta.ts.
  const url = `mailto:${meta.contactEmail}?subject=${encodeURIComponent(MAIL_SUBJECT)}&body=${encodeURIComponent(body)}`;
  return { to: meta.contactEmail, subject: MAIL_SUBJECT, body, url };
}

export interface ContactDeps {
  openUrl(url: string): Promise<void>;
  copy(text: string): Promise<void>;
  notify(message: string): void;
}

export const defaultContactDeps: ContactDeps = {
  openUrl: async (url) => {
    await Linking.openURL(url);
  },
  copy: async (text) => {
    await Clipboard.setStringAsync(text);
  },
  // A dialog stays above the app lock overlay, so it waits until nothing covers the app (P4-h).
  notify: (message) => {
    void whenUnobscured().then(() => Alert.alert(meta.name, message));
  },
};

/**
 * Opens the mail app. Without one (Linking rejects), copies the address and
 * says so; if even that fails, shows the address. Never rejects.
 */
export async function contactAuthor(
  t: Translate,
  info: ContactInfo = contactInfo(),
  deps: ContactDeps = defaultContactDeps,
): Promise<'mail' | 'copied' | 'shown'> {
  const mail = buildContactMail(info);
  try {
    await deps.openUrl(mail.url);
    return 'mail';
  } catch {
    // Fall through to the clipboard.
  }
  try {
    await deps.copy(mail.to);
    deps.notify(t('about.copied', { email: mail.to }));
    return 'copied';
  } catch {
    deps.notify(t('about.noMail', { email: mail.to }));
    return 'shown';
  }
}
