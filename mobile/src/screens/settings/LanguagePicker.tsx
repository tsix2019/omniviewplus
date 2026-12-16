import { Pressable, View } from 'react-native';
import { useTranslation } from 'react-i18next';

import { LANGUAGE_NAMES, LANGUAGES, MACHINE_DRAFT_LANGUAGES } from '@/i18n';
import type { LanguagePref } from '@/stores/prefs';
import { useTheme } from '@/theme/ThemeProvider';
import { AppText, Card } from '@/ui';

export interface LanguagePickerProps {
  value: LanguagePref;
  onChange: (value: LanguagePref) => void;
}

/**
 * The language choice: "System" and then every app language by its own name,
 * one row each (five do not fit a segmented control). A machine-drafted
 * language says so under its name, in the reader's language (p5 decision 3).
 */
export function LanguagePicker({ value, onChange }: LanguagePickerProps) {
  const { t } = useTranslation();
  const { spacing } = useTheme();
  const options: { value: LanguagePref; label: string; note?: string }[] = [
    { value: 'system', label: t('settings.languageSystem') },
    ...LANGUAGES.map((l) => ({
      value: l,
      label: LANGUAGE_NAMES[l],
      note: MACHINE_DRAFT_LANGUAGES.includes(l) ? t('settings.languageMachineDraft') : undefined,
    })),
  ];
  return (
    <Card padded={false}>
      <View accessibilityRole="radiogroup" accessibilityLabel={t('settings.languageSection')}>
        {options.map((option) => {
          const selected = option.value === value;
          return (
            <Pressable
              key={option.value}
              accessibilityRole="radio"
              accessibilityState={{ checked: selected }}
              accessibilityLabel={option.note ? `${option.label}, ${option.note}` : option.label}
              onPress={() => {
                if (!selected) onChange(option.value);
              }}
              // The same row shape as ListRow.
              style={({ pressed }) => ({
                flexDirection: 'row',
                alignItems: 'center',
                gap: spacing.md,
                minHeight: 48,
                paddingVertical: spacing.sm,
                opacity: pressed ? 0.6 : 1,
              })}
            >
              <View style={{ flex: 1, gap: spacing.xxs }}>
                <AppText variant="body" weight={selected ? '600' : '400'}>
                  {option.label}
                </AppText>
                {option.note ? (
                  <AppText variant="footnote" tone="secondary">
                    {option.note}
                  </AppText>
                ) : null}
              </View>
              {selected ? (
                <AppText variant="headline" tone="tint" accessible={false} importantForAccessibility="no">
                  {'✓'}
                </AppText>
              ) : null}
            </Pressable>
          );
        })}
      </View>
    </Card>
  );
}
