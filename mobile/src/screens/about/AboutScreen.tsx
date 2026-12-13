import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Platform, Switch, View } from 'react-native';

import { contactAuthor, contactDetails, contactInfo } from '@/about/contact';
import { openExternal } from '@/about/links';
import { Section } from '@/components/Section';
import { channel as buildChannel, features as buildFeatures, type Channel, type Features } from '@/config/features';
import {
  donateLinksFor,
  LICENSE_URL,
  releasesUrlFor,
  SITE_PAGES,
  sitePage,
  STORE_URLS,
  type DonateLink,
  type SiteLanguage,
} from '@/config/links';
import { meta } from '@/config/meta';
import { resolveLanguage } from '@/i18n';
import { announceUnlessLocked } from '@/security/lockState';
import { useActiveHub } from '@/stores/hubs';
import { usePrefs } from '@/stores/prefs';
import { useTheme } from '@/theme/ThemeProvider';
import { AppText, Banner, Button, Card, ListRow, Screen, TextField } from '@/ui';
import { currentAppVersion, type CheckFailure } from '@/update/check';
import type { InstallError } from '@/update/install';
import { isValidMirror, useUpdateStatus } from '@/update/store';
import { useUpdater, type Updater } from '@/update/useUpdater';

const CHECK_FAILURE_KEYS: Record<CheckFailure, string> = {
  network: 'update.failedNetwork',
  bad_response: 'update.failedBadResponse',
  no_key: 'update.failedNoKey',
  bad_signature: 'update.failedSignature',
  not_listed: 'update.failedNotListed',
  checksum: 'update.failedChecksum',
};

const INSTALL_FAILURE_KEYS: Record<InstallError['reason'], string> = {
  download: 'update.failedDownload',
  checksum: 'update.failedChecksum',
  installer: 'update.failedInstaller',
};

const STAGE_KEYS = {
  downloading: 'update.downloading',
  verifying: 'update.verifying',
  installing: 'update.installing',
} as const;

const DETAILS_SEPARATOR = ' · ';

export interface AboutViewProps {
  features: Features;
  /** Shown as text only; behaviour depends on `features`. */
  channel: Channel;
  appVersion: string;
  hubVersion: string | null;
  storeUrl: string;
  /** releasesUrlFor(features): '' where in-app updates are off (store). */
  releasesUrl: string;
  /** donateLinksFor(features): empty where donation links are off (store). */
  donateLinks: readonly DonateLink[];
  language: SiteLanguage;
  updater: Updater;
  updatePrefs: {
    autoCheck: boolean;
    mirror: string;
    latestVersion: string | null;
    setAutoCheck(value: boolean): void;
    setMirror(value: string): void;
  };
  /** The diagnostic lines the mail will contain, shown before the user writes. */
  contactDetails: readonly string[];
  onContact(): void;
  openUrl(url: string): void;
}

type UpdateProps = Pick<AboutViewProps, 'updater' | 'updatePrefs' | 'openUrl' | 'releasesUrl'>;

/**
 * The outcome of the last check or install. The install and retry buttons
 * only ever pass the offer checkForUpdate produced (held in the updater's
 * state); the screen never builds an offer itself (amendment Task 5 review),
 * and useUpdater refuses any other offer.
 */
function UpdateResult({ updater, openUrl, releasesUrl }: Omit<UpdateProps, 'updatePrefs'>) {
  const { t } = useTranslation();
  const state = updater.state;
  if (state.phase === 'installing') return <Banner tone="info" title={t(STAGE_KEYS[state.stage])} />;
  if (state.phase === 'installFailed') {
    return (
      <>
        <Banner
          tone="danger"
          title={t(INSTALL_FAILURE_KEYS[state.reason])}
          actionLabel={t('update.openRelease')}
          onAction={() => openUrl(state.offer.pageUrl)}
        />
        <Button
          testID="about-retry-install"
          variant="secondary"
          label={t('common.retry')}
          onPress={() => void updater.install(state.offer)}
        />
      </>
    );
  }
  if (state.phase !== 'result') return null;
  const result = state.result;
  if (result.status === 'latest') return <Banner tone="success" title={t('update.upToDate')} />;
  if (result.status === 'error') {
    const banner = <Banner tone="danger" title={t(CHECK_FAILURE_KEYS[result.reason])} />;
    // Without a release key nothing can be verified: point to the release page instead (amendment).
    if (result.reason !== 'no_key' || releasesUrl === '') return banner;
    return (
      <>
        {banner}
        <Button
          testID="about-open-release"
          variant="secondary"
          label={t('update.openRelease')}
          onPress={() => openUrl(releasesUrl)}
        />
      </>
    );
  }
  const offer = result.offer;
  return (
    <>
      <Banner tone="info" title={t('update.available', { version: offer.version })} />
      {offer.kind === 'apk' ? (
        <Button testID="about-install" label={t('update.install')} onPress={() => void updater.install(offer)} />
      ) : null}
      <Button
        testID="about-open-release"
        variant={offer.kind === 'apk' ? 'plain' : 'primary'}
        label={t('update.openRelease')}
        onPress={() => openUrl(offer.pageUrl)}
      />
    </>
  );
}

function UpdateSection({ updater, updatePrefs, openUrl, releasesUrl }: UpdateProps) {
  const { t } = useTranslation();
  const { colors, spacing } = useTheme();
  const [mirror, setMirror] = useState(updatePrefs.mirror);
  const mirrorValid = isValidMirror(mirror);
  const busy = updater.state.phase === 'checking' || updater.state.phase === 'installing';

  // The typed mirror, the value last saved and the current setter, readable
  // when the screen goes away.
  const mirrorRef = useRef({ typed: updatePrefs.mirror, saved: updatePrefs.mirror.trim(), save: updatePrefs.setMirror });
  useEffect(() => {
    mirrorRef.current.save = updatePrefs.setMirror;
  }, [updatePrefs.setMirror]);
  // Only a value isValidMirror accepts is ever stored (preflight B8: no credentials).
  const saveMirror = useCallback(() => {
    const m = mirrorRef.current;
    if (!isValidMirror(m.typed)) return;
    const next = m.typed.trim();
    if (next === m.saved) return;
    m.saved = next;
    m.save(next);
  }, []);
  // Back pops the screen without always ending the edit first: save on leaving too (review follow-up 2).
  useEffect(() => saveMirror, [saveMirror]);
  const changeMirror = (value: string) => {
    mirrorRef.current.typed = value;
    setMirror(value);
  };

  // A success or info banner is no live region (only warnings and failures
  // are), so announce a check that just finished, unless the lock covers the
  // app (review follow-up 3). Failures are read out by their danger banner.
  // A result that was already there when the page opened, or the offer shown
  // again after the installer returned, is not news.
  const lastState = useRef(updater.state);
  useEffect(() => {
    const state = updater.state;
    const was = lastState.current;
    lastState.current = state;
    if (state === was || state.phase !== 'result' || was.phase === 'installing') return;
    const result = state.result;
    if (result.status === 'latest') announceUnlessLocked(t('update.upToDate'));
    else if (result.status === 'available') {
      announceUnlessLocked(t('update.available', { version: result.offer.version }));
    }
  }, [updater.state, t]);
  return (
    <View testID="about-update">
      <Section title={t('update.header')}>
        <Card>
          <ListRow title={t('update.latest')} value={updatePrefs.latestVersion ?? t('update.unknown')} />
          <ListRow
            title={t('update.autoCheck')}
            trailing={
              <Switch
                accessibilityLabel={t('update.autoCheck')}
                value={updatePrefs.autoCheck}
                onValueChange={updatePrefs.setAutoCheck}
                trackColor={{ true: colors.tint, false: colors.surfaceMuted }}
              />
            }
          />
        </Card>
        <View style={{ gap: spacing.sm }}>
          <Button
            testID="about-check-update"
            label={updater.state.phase === 'checking' ? t('update.checking') : t('update.check')}
            loading={updater.state.phase === 'checking'}
            disabled={busy}
            onPress={() => void updater.check()}
          />
          <UpdateResult updater={updater} openUrl={openUrl} releasesUrl={releasesUrl} />
        </View>
        <TextField
          label={t('update.mirror')}
          helper={t('update.mirrorHint')}
          error={mirrorValid ? null : t('update.mirrorInvalid')}
          value={mirror}
          onChangeText={changeMirror}
          onEndEditing={saveMirror}
          onSubmitEditing={saveMirror}
          autoCapitalize="none"
          autoCorrect={false}
          keyboardType="url"
        />
      </Section>
    </View>
  );
}

export function AboutView(props: AboutViewProps) {
  const { t } = useTranslation();
  const { spacing } = useTheme();
  const { features, openUrl } = props;
  const details = props.contactDetails.join(DETAILS_SEPARATOR);
  return (
    <Screen scroll>
      <View style={{ gap: spacing.xl }}>
        <Card>
          <ListRow title={t('about.version')} value={props.appVersion} />
          <ListRow
            title={t('about.channel')}
            value={props.channel === 'direct' ? t('about.channelDirect') : t('about.channelStore')}
          />
          <ListRow title={t('about.hubVersion')} value={props.hubVersion ?? t('about.noHub')} />
        </Card>

        {features.inAppUpdate ? (
          <UpdateSection
            updater={props.updater}
            updatePrefs={props.updatePrefs}
            openUrl={openUrl}
            releasesUrl={props.releasesUrl}
          />
        ) : props.storeUrl ? (
          <Button testID="about-store" label={t('update.goToStore')} onPress={() => openUrl(props.storeUrl)} />
        ) : null}

        <Card>
          {features.contactAuthor ? (
            <View testID="about-contact">
              <ListRow title={t('about.contact')} subtitle={t('about.contactHint')} chevron onPress={props.onContact} />
              <AppText variant="caption" tone="tertiary" selectable>
                {details}
              </AppText>
            </View>
          ) : null}
          <ListRow title={t('about.repo')} chevron onPress={() => openUrl(meta.repoUrl)} />
          <ListRow title={t('about.issues')} chevron onPress={() => openUrl(meta.issuesUrl)} />
          <ListRow title={t('about.site')} chevron onPress={() => openUrl(sitePage('', props.language))} />
          <ListRow title={t('about.license')} value={meta.license} chevron onPress={() => openUrl(LICENSE_URL)} />
          <ListRow
            title={t('about.privacy')}
            chevron
            onPress={() => openUrl(sitePage(SITE_PAGES.privacy, props.language))}
          />
        </Card>

        {features.donateLinks && props.donateLinks.length > 0 ? (
          <View testID="about-donate">
            <Section title={t('about.donate')}>
              <Card>
                {props.donateLinks.map((link) => (
                  <ListRow key={link.url} title={link.label} chevron onPress={() => openUrl(link.url)} />
                ))}
              </Card>
            </Section>
          </View>
        ) : null}
      </View>
    </Screen>
  );
}

export default function AboutScreen() {
  const { t } = useTranslation();
  const updater = useUpdater();
  const autoCheck = usePrefs((s) => s.updateAutoCheck);
  const mirror = usePrefs((s) => s.updateMirror);
  const languagePref = usePrefs((s) => s.language);
  const latestVersion = useUpdateStatus((s) => s.latestVersion);
  const hub = useActiveHub();
  const info = contactInfo();
  const updatePrefs = {
    autoCheck,
    mirror,
    latestVersion,
    setAutoCheck: (value: boolean) => usePrefs.getState().setUpdateAutoCheck(value),
    setMirror: (value: string) => usePrefs.getState().setUpdateMirror(value),
  };
  return (
    <AboutView
      features={buildFeatures}
      channel={buildChannel}
      appVersion={currentAppVersion()}
      hubVersion={hub && !hub.signedOut ? hub.version : null}
      storeUrl={Platform.OS === 'ios' ? STORE_URLS.ios : STORE_URLS.android}
      releasesUrl={releasesUrlFor(buildFeatures)}
      donateLinks={donateLinksFor(buildFeatures)}
      language={resolveLanguage(languagePref)}
      updater={updater}
      updatePrefs={updatePrefs}
      contactDetails={contactDetails(info)}
      onContact={() => {
        contactAuthor((key, options) => String(t(key, options ?? {})), info).catch(() => undefined);
      }}
      openUrl={openExternal}
    />
  );
}
