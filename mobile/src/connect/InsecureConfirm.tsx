import { useTranslation } from 'react-i18next';
import { Pressable, View } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';
import { AppText, Banner } from '@/ui';

export interface InsecureConfirmProps {
  value: boolean;
  onChange: (value: boolean) => void;
  testID?: string;
}

/** Warning for plain-http hubs plus the "I understand" checkbox that unlocks submitting. */
export function InsecureConfirm({ value, onChange, testID }: InsecureConfirmProps) {
  const { t } = useTranslation();
  const { colors, radius, spacing } = useTheme();
  return (
    <View testID={testID} style={{ gap: spacing.sm }}>
      <Banner tone="warning" title={t('connect.insecureTitle')} message={t('connect.insecureMessage')} />
      <Pressable
        accessibilityRole="checkbox"
        accessibilityState={{ checked: value }}
        accessibilityLabel={t('connect.insecureConfirm')}
        onPress={() => onChange(!value)}
        style={{ flexDirection: 'row', alignItems: 'center', gap: spacing.md, minHeight: 44 }}
      >
        <View
          style={{
            width: 24,
            height: 24,
            borderRadius: radius.sm / 2,
            borderWidth: 2,
            borderColor: value ? colors.tint : colors.border,
            backgroundColor: value ? colors.tint : 'transparent',
            alignItems: 'center',
            justifyContent: 'center',
          }}
        >
          {value ? (
            <AppText variant="footnote" tone="onTint" weight="700">
              {'\u2713'}
            </AppText>
          ) : null}
        </View>
        <AppText variant="body" style={{ flex: 1 }}>
          {t('connect.insecureConfirm')}
        </AppText>
      </Pressable>
    </View>
  );
}
