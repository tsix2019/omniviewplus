import type { ReactNode } from 'react';
import { Platform, RefreshControl, ScrollView, StyleSheet, View, type ViewStyle } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { useTheme } from '@/theme/ThemeProvider';

export interface ScreenProps {
  children: ReactNode;
  scroll?: boolean;
  padded?: boolean;
  /** Android draws edge to edge: add the bottom safe area. Pass false inside tabs. */
  bottomInset?: boolean;
  refreshing?: boolean;
  onRefresh?: () => void;
  testID?: string;
}

export function Screen({
  children,
  scroll = true,
  padded = true,
  bottomInset = true,
  refreshing = false,
  onRefresh,
  testID,
}: ScreenProps) {
  const { colors, spacing } = useTheme();
  const insets = useSafeAreaInsets();
  // On iOS contentInsetAdjustmentBehavior="automatic" already handles the safe area.
  const extraBottom = bottomInset && Platform.OS === 'android' ? insets.bottom : 0;
  const content: ViewStyle = {
    padding: padded ? spacing.lg : 0,
    paddingBottom: (padded ? spacing.xl : 0) + extraBottom,
    gap: spacing.md,
  };

  if (!scroll) {
    return (
      <View testID={testID} style={[styles.fill, { backgroundColor: colors.background }, content]}>
        {children}
      </View>
    );
  }

  return (
    <ScrollView
      testID={testID}
      style={[styles.fill, { backgroundColor: colors.background }]}
      contentContainerStyle={content}
      contentInsetAdjustmentBehavior="automatic"
      keyboardShouldPersistTaps="handled"
      automaticallyAdjustKeyboardInsets
      refreshControl={
        onRefresh ? (
          <RefreshControl
            refreshing={refreshing}
            onRefresh={onRefresh}
            tintColor={colors.textSecondary}
            colors={[colors.tint]}
          />
        ) : undefined
      }
    >
      {children}
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  fill: { flex: 1 },
});
