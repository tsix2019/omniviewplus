import Constants from 'expo-constants';

export type Channel = 'direct' | 'store';

export interface Features {
  /** Check for updates in the app and download the installer. */
  inAppUpdate: boolean;
  /** Sponsor / donation links to external sites. */
  donateLinks: boolean;
  contactAuthor: boolean;
  push: boolean;
  widgets: boolean;
}

// The single source of truth for channel differences. Screens read
// `features.*`; they never compare `channel` themselves.
const table: Record<Channel, Features> = {
  direct: { inAppUpdate: true, donateLinks: true, contactAuthor: true, push: true, widgets: true },
  store: { inAppUpdate: false, donateLinks: false, contactAuthor: true, push: true, widgets: true },
};

export function featuresFor(c: Channel): Features {
  return table[c];
}

function readChannel(): Channel {
  const raw: unknown = Constants.expoConfig?.extra?.channel;
  return raw === 'store' ? 'store' : 'direct';
}

export const channel: Channel = readChannel();
export const features: Features = featuresFor(channel);
