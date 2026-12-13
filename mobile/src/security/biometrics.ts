import * as LocalAuthentication from 'expo-local-authentication';

export type BiometricAvailability = 'available' | 'noHardware' | 'notEnrolled';

/** Whether Face ID, Touch ID or a fingerprint can be used. A failing check counts as no sensor. */
export async function biometricAvailability(): Promise<BiometricAvailability> {
  try {
    if (!(await LocalAuthentication.hasHardwareAsync())) return 'noHardware';
    if (!(await LocalAuthentication.isEnrolledAsync())) return 'notEnrolled';
    return 'available';
  } catch {
    return 'noHardware';
  }
}

/**
 * The result of one system prompt:
 * - success: the owner was verified;
 * - lockout: too many failed attempts;
 * - unavailable: the device has nothing to verify with (no biometrics and no
 *   passcode, or the sensor cannot be used);
 * - failed: anything else, including cancelling and a prompt that throws.
 */
export type AuthOutcome = 'success' | 'failed' | 'lockout' | 'unavailable';

const UNAVAILABLE: ReadonlySet<string> = new Set(['not_enrolled', 'not_available', 'passcode_not_set']);

/** Shows the system prompt. The device passcode is allowed as a fallback, so removed biometrics never shut the owner out. */
export async function verifyOwner(prompt: { message: string; cancel: string }): Promise<AuthOutcome> {
  try {
    const result = await LocalAuthentication.authenticateAsync({
      promptMessage: prompt.message,
      cancelLabel: prompt.cancel,
      disableDeviceFallback: false,
    });
    if (result?.success === true) return 'success';
    const error: unknown = result?.error;
    if (typeof error === 'string' && UNAVAILABLE.has(error)) return 'unavailable';
    if (error === 'lockout') return 'lockout';
    return 'failed';
  } catch {
    return 'failed';
  }
}

/** True only after a successful system prompt. */
export async function authenticate(prompt: { message: string; cancel: string }): Promise<boolean> {
  return (await verifyOwner(prompt)) === 'success';
}

/** The language-pack key that explains an unsuccessful outcome. */
export function outcomeMessageKey(outcome: Exclude<AuthOutcome, 'success'>): string {
  if (outcome === 'lockout') return 'lock.lockedOut';
  if (outcome === 'unavailable') return 'lock.unavailable';
  return 'lock.failed';
}
