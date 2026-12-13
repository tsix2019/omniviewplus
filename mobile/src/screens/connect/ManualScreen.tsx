import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { connectWithCode, connectWithPassword } from '@/connect/actions';
import { needsTotp } from '@/connect/errors';
import { InsecureConfirm } from '@/connect/InsecureConfirm';
import { normalizePairCode } from '@/connect/pairingUri';
import { RevokeFailedNotice } from '@/connect/RevokeFailedNotice';
import { normalizeHubUrl } from '@/connect/url';
import { useConnectAttempt } from '@/connect/useConnectAttempt';
import { Banner, Button, Screen, SegmentedControl, TextField } from '@/ui';

type Mode = 'code' | 'password';
type Field = 'address' | 'code' | 'username' | 'password' | 'totp';

const URL_ERRORS = { empty: 'connect.urlRequired', invalid: 'connect.urlInvalid' } as const;

/** A recovery code as the hub issues it (hub/auth/totp.go): "xxxxx-xxxxx", lower-case base32. */
const RECOVERY_CODE = /^[a-z2-7]{5}-[a-z2-7]{5}$/;
const RECOVERY_CODE_LENGTH = 11;

/**
 * The second factor as the hub accepts it in MobileLoginRequest.totp, or null
 * when the hub would refuse it anyway. Like hub/auth, a TOTP code is exactly 6
 * digits after trimming, and a recovery code is compared trimmed and
 * lower-cased; the lower-cased form is what is sent.
 */
export function normalizeSecondFactor(input: string): string | null {
  const value = input.trim().toLowerCase();
  if (/^[0-9]{6}$/.test(value) || RECOVERY_CODE.test(value)) return value;
  return null;
}

/** Adds a hub by typed address plus a pairing code (never a key) or user name and password. */
export default function ManualScreen() {
  const { t } = useTranslation();
  const attempt = useConnectAttempt();
  const [address, setAddress] = useState('');
  const [mode, setMode] = useState<Mode>('code');
  const [code, setCode] = useState('');
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [totp, setTotp] = useState('');
  const [showTotp, setShowTotp] = useState(false);
  const [acknowledged, setAcknowledged] = useState(false);
  const [fieldErrors, setFieldErrors] = useState<Partial<Record<Field, string>>>({});

  const checked = normalizeHubUrl(address);
  const insecure = checked.ok && checked.insecure;
  const attemptMode = mode === 'code' ? 'pair' : 'login';
  const error = attempt.errorFor(attemptMode);

  async function submit() {
    const errors: Partial<Record<Field, string>> = {};
    if (!checked.ok) errors.address = t(URL_ERRORS[checked.reason]);
    const pairCode = mode === 'code' ? normalizePairCode(code) : null;
    if (mode === 'code' && pairCode === null) errors.code = t('connect.codeInvalid');
    if (mode === 'password') {
      if (username.trim() === '') errors.username = t('connect.required');
      if (password === '') errors.password = t('connect.required');
      if (showTotp) {
        if (totp.trim() === '') errors.totp = t('connect.required');
        else if (normalizeSecondFactor(totp) === null) errors.totp = t('connect.totpInvalid');
      }
    }
    setFieldErrors(errors);
    attempt.clearError(attemptMode);
    if (!checked.ok || Object.keys(errors).length > 0) return;

    const url = checked.url;
    if (pairCode !== null) {
      await attempt.run('pair', () => connectWithCode(url, pairCode));
      return;
    }
    const err = await attempt.run('login', () =>
      connectWithPassword(url, {
        username: username.trim(),
        password,
        ...(showTotp ? { totp: normalizeSecondFactor(totp) ?? '' } : {}),
      }),
    );
    if (needsTotp(err)) setShowTotp(true);
  }

  if (attempt.revokeFailed) return <RevokeFailedNotice onContinue={attempt.finish} />;

  return (
    <Screen>
      <TextField
        label={t('connect.urlLabel')}
        helper={t('connect.urlHelper')}
        error={fieldErrors.address}
        value={address}
        onChangeText={(text) => {
          setAddress(text);
          setAcknowledged(false);
        }}
        autoCapitalize="none"
        autoCorrect={false}
        keyboardType="url"
        textContentType="URL"
      />
      {insecure ? <InsecureConfirm value={acknowledged} onChange={setAcknowledged} /> : null}
      <SegmentedControl
        accessibilityLabel={t('connect.modeLabel')}
        value={mode}
        onChange={(next) => {
          // Each mode keeps its own server error: a sign-in lockout stays
          // explained when the user comes back to the password form.
          setMode(next);
          setFieldErrors({});
        }}
        options={[
          { value: 'code', label: t('connect.modeCode') },
          { value: 'password', label: t('connect.modePassword') },
        ]}
      />
      {mode === 'code' ? (
        <TextField
          label={t('connect.codeLabel')}
          helper={t('connect.codeHelper')}
          error={fieldErrors.code}
          value={code}
          onChangeText={setCode}
          keyboardType="number-pad"
          autoCorrect={false}
          maxLength={9}
        />
      ) : (
        <>
          <TextField
            label={t('connect.usernameLabel')}
            error={fieldErrors.username}
            value={username}
            onChangeText={setUsername}
            autoCapitalize="none"
            autoCorrect={false}
            autoComplete="username"
            textContentType="username"
          />
          <TextField
            label={t('connect.passwordLabel')}
            error={fieldErrors.password}
            value={password}
            onChangeText={setPassword}
            secureTextEntry
            autoComplete="current-password"
            textContentType="password"
          />
          {showTotp ? (
            // Not a number pad: a recovery code (xxxxx-xxxxx) has letters.
            // The one-time-code hints still let the system offer a code.
            <TextField
              label={t('connect.totpLabel')}
              helper={t('connect.totpHelper')}
              error={fieldErrors.totp}
              value={totp}
              onChangeText={setTotp}
              autoCapitalize="none"
              autoCorrect={false}
              spellCheck={false}
              autoComplete="one-time-code"
              textContentType="oneTimeCode"
              maxLength={RECOVERY_CODE_LENGTH}
            />
          ) : null}
        </>
      )}
      {error ? <Banner tone="danger" title={t('common.errorTitle')} message={t(error.key, error.params)} /> : null}
      <Button
        label={mode === 'code' ? t('connect.submitPair') : t('connect.submitLogin')}
        onPress={() => void submit()}
        loading={attempt.busy}
        disabled={(insecure && !acknowledged) || attempt.isWaiting(attemptMode)}
      />
    </Screen>
  );
}
