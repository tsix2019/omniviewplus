// Config plugin: chooses how Android release builds are signed. Gradle reads
// the environment when it runs, so one prebuild serves every case:
//
// - OVP_ANDROID_UNSIGNED_RELEASE=1: the release APK is left unsigned
//   (app-release-unsigned.apk; any value other than 1, 0 or empty stops the build). The
//   release workflow builds this way in a job that holds no secrets; a
//   separate job signs the APK with apksigner and never runs npm or Gradle
//   (decision P4-a, p4-04 preflight B2).
// - OVP_ANDROID_KEYSTORE (plus OVP_ANDROID_KEYSTORE_PASSWORD,
//   OVP_ANDROID_KEY_ALIAS, OVP_ANDROID_KEY_PASSWORD): signed with that
//   keystore, for people who build and sign on their own machine.
// - Neither: signed with the debug key, which is fine for checks and local
//   testing but cannot upgrade an APK signed with the real key.
//
// The regular expressions match the SDK 58 template
// (node_modules/expo/template.tgz, package/android/app/build.gradle); the
// plugin throws rather than guess when the template changes.
const { withAppBuildGradle } = require('expo/config-plugins');

const MARKER = '// ovp-release-signing';
const OPENING = '    signingConfigs {\n';
const RELEASE_LINE = /(\/\/ see https:\/\/reactnative\.dev\/docs\/signed-apk-android\.\n\s*)signingConfig signingConfigs\.debug/;

const RELEASE_CONFIG = [
  '    signingConfigs {',
  `        ${MARKER}`,
  // A typo such as "true" must fail, not quietly sign with the debug key.
  "        def ovpUnsigned = System.getenv('OVP_ANDROID_UNSIGNED_RELEASE') ?: ''",
  "        if (!(ovpUnsigned in ['', '0', '1'])) {",
  '            throw new GradleException("OVP_ANDROID_UNSIGNED_RELEASE must be 1, 0 or empty, got \'${ovpUnsigned}\'")',
  '        }',
  "        if (System.getenv('OVP_ANDROID_KEYSTORE')) {",
  '            release {',
  "                storeFile file(System.getenv('OVP_ANDROID_KEYSTORE'))",
  "                storePassword System.getenv('OVP_ANDROID_KEYSTORE_PASSWORD')",
  "                keyAlias System.getenv('OVP_ANDROID_KEY_ALIAS')",
  "                keyPassword System.getenv('OVP_ANDROID_KEY_PASSWORD')",
  '            }',
  '        }',
  '',
].join('\n');

const RELEASE_SIGNING =
  "signingConfig(System.getenv('OVP_ANDROID_UNSIGNED_RELEASE') == '1' ? null : " +
  "(System.getenv('OVP_ANDROID_KEYSTORE') ? signingConfigs.release : signingConfigs.debug))";

function applyReleaseSigning(src) {
  if (src.includes(MARKER)) return src;
  if (!src.includes(OPENING)) {
    throw new Error('withReleaseSigning: signingConfigs block not found in android/app/build.gradle');
  }
  if (!RELEASE_LINE.test(src)) {
    throw new Error('withReleaseSigning: the release build type does not use signingConfigs.debug as expected');
  }
  return src.replace(OPENING, RELEASE_CONFIG).replace(RELEASE_LINE, `$1${RELEASE_SIGNING}`);
}

function withReleaseSigning(config) {
  return withAppBuildGradle(config, (mod) => {
    if (mod.modResults.language !== 'groovy') {
      throw new Error('withReleaseSigning: only a Groovy build.gradle is supported');
    }
    mod.modResults.contents = applyReleaseSigning(mod.modResults.contents);
    return mod;
  });
}

module.exports = withReleaseSigning;
module.exports.applyReleaseSigning = applyReleaseSigning;
