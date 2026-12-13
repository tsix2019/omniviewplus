import { useTranslation } from 'react-i18next';
import { Pressable, ScrollView } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';
import { AppText } from '@/ui';

export interface GroupChipsProps {
  groups: readonly string[];
  value: string | null;
  onChange: (group: string | null) => void;
}

const ALL_KEY = '\u0000all';

/** "All groups" plus one chip per group; a single-choice radio group. */
export function GroupChips({ groups, value, onChange }: GroupChipsProps) {
  const { t } = useTranslation();
  const { colors, spacing, radius } = useTheme();
  const options: { key: string; label: string; group: string | null }[] = [
    { key: ALL_KEY, label: t('overview.allGroups'), group: null },
    ...groups.map((g) => ({ key: g, label: g, group: g })),
  ];
  return (
    <ScrollView
      horizontal
      showsHorizontalScrollIndicator={false}
      accessibilityRole="radiogroup"
      accessibilityLabel={t('overview.groupLabel')}
      contentContainerStyle={{ gap: spacing.sm }}
    >
      {options.map((option) => {
        const selected = option.group === value;
        return (
          <Pressable
            key={option.key}
            onPress={() => {
              if (!selected) onChange(option.group);
            }}
            accessibilityRole="radio"
            accessibilityLabel={option.label}
            accessibilityState={{ checked: selected, selected }}
            style={{
              minHeight: 44,
              minWidth: 44,
              justifyContent: 'center',
              paddingHorizontal: spacing.md,
              borderRadius: radius.pill,
              borderWidth: 1,
              borderColor: selected ? colors.tint : colors.border,
              backgroundColor: selected ? colors.tint : colors.surface,
            }}
          >
            <AppText variant="subhead" weight={selected ? '600' : '400'} tone={selected ? 'onTint' : 'primary'}>
              {option.label}
            </AppText>
          </Pressable>
        );
      })}
    </ScrollView>
  );
}
