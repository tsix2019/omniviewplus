// The only file that imports expo-glass-effect and expo-blur. Screens use
// <Glass>, <GlassGroup> and <GlassBackdrop> instead (phase 4 spec 7.1).
import { BlurTargetView, BlurView } from 'expo-blur';
import { GlassContainer, GlassView, isGlassEffectAPIAvailable, isLiquidGlassAvailable } from 'expo-glass-effect';
import { useEffect, useState, type ComponentProps, type ReactNode } from 'react';
import {
  AccessibilityInfo,
  Platform,
  StyleSheet,
  View,
  type ColorValue,
  type StyleProp,
  type ViewProps,
  type ViewStyle,
} from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';

export type GlassMode = 'liquid' | 'blur' | 'material' | 'opaque';

export interface GlassEnv {
  os: string;
  /** iOS major version, or the Android API level. */
  version: number;
  liquidGlass: boolean;
  reduceTransparency: boolean;
}

export function glassModeFor(env: GlassEnv): GlassMode {
  if (env.reduceTransparency) return 'opaque';
  if (env.os === 'ios') return env.version >= 26 && env.liquidGlass ? 'liquid' : 'blur';
  if (env.os === 'android') return env.version >= 31 ? 'material' : 'opaque';
  return 'opaque';
}

export function osMajorVersion(version: string | number): number {
  if (typeof version === 'number') return version;
  const major = Number.parseInt(version, 10);
  return Number.isFinite(major) ? major : 0;
}

let liquidCache: boolean | null = null;

/** Liquid Glass can be used: iOS 26+, the runtime API exists and the app is built for it. */
export function liquidGlassSupported(): boolean {
  if (liquidCache === null) {
    try {
      // isGlassEffectAPIAvailable guards against iOS 26 betas that lack the API.
      liquidCache = Platform.OS === 'ios' && isGlassEffectAPIAvailable() && isLiquidGlassAvailable();
    } catch {
      liquidCache = false;
    }
  }
  return liquidCache;
}

/** The iOS "Reduce Transparency" setting. React Native reports false on Android. */
export function useReduceTransparency(): boolean {
  const [enabled, setEnabled] = useState(false);
  useEffect(() => {
    let alive = true;
    Promise.resolve(AccessibilityInfo.isReduceTransparencyEnabled())
      .then((value) => {
        if (alive) setEnabled(value);
      })
      .catch(() => {});
    const subscription = AccessibilityInfo.addEventListener('reduceTransparencyChanged', setEnabled);
    return () => {
      alive = false;
      subscription.remove();
    };
  }, []);
  return enabled;
}

export function useGlassMode(): GlassMode {
  const reduceTransparency = useReduceTransparency();
  return glassModeFor({
    os: Platform.OS,
    version: osMajorVersion(Platform.Version),
    liquidGlass: liquidGlassSupported(),
    reduceTransparency,
  });
}

export interface GlassProps extends ViewProps {
  children?: ReactNode;
  /** Corner radius. Default: theme.radius.lg. */
  radius?: number;
  /** Liquid mode: react to touches (GlassView isInteractive). */
  interactive?: boolean;
  /** Liquid mode: tint of the glass. */
  tintColor?: ColorValue;
  /** Android: ref of a <GlassBackdrop> whose content is blurred behind this surface. */
  blurTarget?: ComponentProps<typeof BlurView>['blurTarget'];
  /** Blur intensity 1–100. Default 70. */
  intensity?: number;
  /** Overrides the detected mode. */
  mode?: GlassMode;
}

export function Glass({
  children,
  radius,
  interactive = false,
  tintColor,
  blurTarget,
  intensity = 70,
  mode,
  style,
  ...rest
}: GlassProps) {
  const theme = useTheme();
  const detected = useGlassMode();
  const effective = mode ?? detected;
  const shape: ViewStyle = { borderRadius: radius ?? theme.radius.lg };
  const tint = theme.scheme === 'dark' ? 'systemMaterialDark' : 'systemMaterialLight';
  const stroke: ViewStyle = { borderWidth: 1, borderColor: theme.colors.highlight };

  switch (effective) {
    case 'liquid':
      return (
        <GlassView
          {...rest}
          glassEffectStyle="regular"
          isInteractive={interactive}
          tintColor={tintColor}
          colorScheme={theme.scheme}
          style={[shape, style]}
        >
          {children}
        </GlassView>
      );
    case 'blur':
      return (
        <BlurView {...rest} intensity={intensity} tint={tint} style={[shape, styles.clip, style]}>
          {children}
        </BlurView>
      );
    case 'material':
      if (blurTarget) {
        return (
          <BlurView
            {...rest}
            intensity={intensity}
            tint={tint}
            blurMethod="dimezisBlurViewSdk31Plus"
            blurTarget={blurTarget}
            style={[shape, styles.clip, stroke, style]}
          >
            {children}
          </BlurView>
        );
      }
      return (
        <View {...rest} style={[shape, { backgroundColor: theme.colors.surfaceTranslucent }, stroke, style]}>
          {children}
        </View>
      );
    default:
      return (
        <View {...rest} style={[shape, { backgroundColor: theme.colors.surface }, style]}>
          {children}
        </View>
      );
  }
}

export interface GlassGroupProps {
  children: ReactNode;
  /** Liquid mode: distance at which neighbouring glass shapes merge. */
  spacing?: number;
  style?: StyleProp<ViewStyle>;
  testID?: string;
  mode?: GlassMode;
}

export function GlassGroup({ children, spacing, style, testID, mode }: GlassGroupProps) {
  const detected = useGlassMode();
  if ((mode ?? detected) === 'liquid') {
    return (
      <GlassContainer spacing={spacing} style={style} testID={testID}>
        {children}
      </GlassContainer>
    );
  }
  return (
    <View style={style} testID={testID}>
      {children}
    </View>
  );
}

/** Wrap content that floating <Glass blurTarget={ref}> surfaces should blur on Android. */
export const GlassBackdrop = BlurTargetView;

const styles = StyleSheet.create({
  clip: { overflow: 'hidden' },
});
