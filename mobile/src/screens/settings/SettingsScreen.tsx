import { router } from 'expo-router';
import { useTranslation } from 'react-i18next';

import type { Role } from '@/api/types';
import { Section } from '@/components/Section';
import { useStatusPagesAvailable } from '@/data/roles';
import { screenRoutes } from '@/navigation/links';
import { BiometricRow } from '@/security/BiometricRow';
import { useActiveHub } from '@/stores/hubs';
import { usePrefs, type LanguagePref, type ThemeMode } from '@/stores/prefs';
import { Card, ListRow, Screen, SegmentedControl } from '@/ui';

import { AboutRow } from './AboutRow';
import { NotificationsRow } from './NotificationsRow';

export const ROLE_KEYS = {
  viewer: 'role.viewer',
  operator: 'role.operator',
  admin: 'role.admin',
} as const satisfies Record<Role, string>;

export default function SettingsScreen() {
  const { t } = useTranslation();
  const hub = useActiveHub();
  const themeMode = usePrefs((state) => state.themeMode);
  const language = usePrefs((state) => state.language);
  const statusPages = useStatusPagesAvailable();

  const themeOptions: { value: ThemeMode; label: string }[] = [
    { value: 'system', label: t('settings.themeSystem') },
    { value: 'light', label: t('settings.themeLight') },
    { value: 'dark', label: t('settings.themeDark') },
  ];
  // Language names are written in their own language in both packs.
  const languageOptions: { value: LanguagePref; label: string }[] = [
    { value: 'system', label: t('settings.languageSystem') },
    { value: 'zh-CN', label: t('settings.languageZh') },
    { value: 'en', label: t('settings.languageEn') },
  ];

  // The root layout applies both choices: ThemeProvider (and Appearance for the
  // native header, tab bar and dialogs) and applyLanguage.
  return (
    <Screen bottomInset={false}>
      <Section title={t('settings.serverSection')}>
        <Card padded={false}>
          {hub ? (
            <ListRow
              title={hub.name}
              subtitle={hub.baseUrl}
              value={t(ROLE_KEYS[hub.user.role])}
              onPress={() => router.push(screenRoutes.hubs)}
            />
          ) : null}
          <ListRow title={t('settings.manageHubs')} onPress={() => router.push(screenRoutes.hubs)} />
          {statusPages ? (
            <ListRow title={t('statusPages.title')} onPress={() => router.push(screenRoutes.statusPages)} />
          ) : null}
        </Card>
      </Section>
      <Section title={t('settings.notificationsSection')}>
        <Card padded={false}>
          <NotificationsRow />
        </Card>
      </Section>
      <Section title={t('settings.appearanceSection')}>
        <SegmentedControl
          options={themeOptions}
          value={themeMode}
          onChange={(mode) => usePrefs.getState().setThemeMode(mode)}
          accessibilityLabel={t('settings.appearanceSection')}
        />
      </Section>
      <Section title={t('settings.languageSection')}>
        <SegmentedControl
          options={languageOptions}
          value={language}
          onChange={(value) => usePrefs.getState().setLanguage(value)}
          accessibilityLabel={t('settings.languageSection')}
        />
      </Section>
      <Section title={t('settings.securitySection')}>
        <Card padded={false}>
          <BiometricRow />
        </Card>
      </Section>
      <AboutRow />
    </Screen>
  );
}
