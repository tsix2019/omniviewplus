import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { gunzipSync } from 'node:zlib';

// The plugin is plain CommonJS so Expo can load it during prebuild.
const { applyReleaseSigning } = require('../withReleaseSigning') as { applyReleaseSigning(src: string): string };

// The relevant part of templates/expo-template-bare-minimum/android/app/build.gradle (SDK 58).
const TEMPLATE = [
  '    signingConfigs {',
  '        debug {',
  "            storeFile file('debug.keystore')",
  "            storePassword 'android'",
  "            keyAlias 'androiddebugkey'",
  "            keyPassword 'android'",
  '        }',
  '    }',
  '    buildTypes {',
  '        debug {',
  '            signingConfig signingConfigs.debug',
  '        }',
  '        release {',
  '            // Caution! In production, you need to generate your own keystore file.',
  '            // see https://reactnative.dev/docs/signed-apk-android.',
  '            signingConfig signingConfigs.debug',
  "            def enableShrinkResources = findProperty('android.enableShrinkResourcesInReleaseBuilds') ?: 'false'",
  '        }',
  '    }',
  '',
].join('\n');

const RELEASE_LINE =
  "signingConfig(System.getenv('OVP_ANDROID_UNSIGNED_RELEASE') == '1' ? null : " +
  "(System.getenv('OVP_ANDROID_KEYSTORE') ? signingConfigs.release : signingConfigs.debug))";

// Reads one file out of the template that `expo prebuild` really uses
// (node_modules/expo/template.tgz, a gzipped ustar archive).
function templateFile(path: string): string {
  const tar = gunzipSync(readFileSync(join(require.resolve('expo/package.json'), '..', 'template.tgz')));
  const field = (start: number, length: number) => tar.toString('utf8', start, start + length).replace(/\0[\s\S]*$/, '');
  for (let offset = 0; offset + 512 <= tar.length; ) {
    const name = field(offset, 100);
    if (name === '') break;
    const prefix = field(offset + 345, 155);
    const size = parseInt(field(offset + 124, 12).trim() || '0', 8);
    const full = prefix ? `${prefix}/${name}` : name;
    if (full === path) return tar.toString('utf8', offset + 512, offset + 512 + size);
    offset += 512 + Math.ceil(size / 512) * 512;
  }
  throw new Error(`${path} is not in the Expo template`);
}

describe('applyReleaseSigning', () => {
  it('adds a release signing config read from the environment', () => {
    const out = applyReleaseSigning(TEMPLATE);
    expect(out).toContain("if (System.getenv('OVP_ANDROID_KEYSTORE')) {");
    expect(out).toContain("storeFile file(System.getenv('OVP_ANDROID_KEYSTORE'))");
    expect(out).toContain("storePassword System.getenv('OVP_ANDROID_KEYSTORE_PASSWORD')");
    expect(out).toContain("keyAlias System.getenv('OVP_ANDROID_KEY_ALIAS')");
    expect(out).toContain("keyPassword System.getenv('OVP_ANDROID_KEY_PASSWORD')");
  });

  // P4-a / preflight B2: CI builds the release APK unsigned in a job without
  // secrets; a separate job signs it with apksigner and never runs Gradle.
  it('builds an unsigned release APK when OVP_ANDROID_UNSIGNED_RELEASE=1', () => {
    const out = applyReleaseSigning(TEMPLATE);
    expect(out).toContain(`            // see https://reactnative.dev/docs/signed-apk-android.\n            ${RELEASE_LINE}\n`);
    expect(out.match(/signingConfig signingConfigs\.debug$/gm)).toHaveLength(1);
  });

  // Review M1: a value such as "true" must not quietly fall back to the debug key.
  it('stops the Gradle build on an unknown OVP_ANDROID_UNSIGNED_RELEASE', () => {
    const out = applyReleaseSigning(TEMPLATE);
    expect(out).toContain("def ovpUnsigned = System.getenv('OVP_ANDROID_UNSIGNED_RELEASE') ?: ''");
    expect(out).toContain("if (!(ovpUnsigned in ['', '0', '1'])) {");
    expect(out).toContain('throw new GradleException(');
  });

  it('keeps debug builds on the debug key', () => {
    const out = applyReleaseSigning(TEMPLATE);
    expect(out).toContain('        debug {\n            signingConfig signingConfigs.debug\n        }');
  });

  it('is idempotent', () => {
    const once = applyReleaseSigning(TEMPLATE);
    expect(applyReleaseSigning(once)).toBe(once);
  });

  it('refuses a build.gradle it does not recognise', () => {
    expect(() => applyReleaseSigning('android {}')).toThrow('withReleaseSigning: signingConfigs block not found');
    const moved = TEMPLATE.replace('// see https://reactnative.dev/docs/signed-apk-android.\n', '');
    expect(() => applyReleaseSigning(moved)).toThrow('withReleaseSigning: the release build type');
  });

  // Preflight D11: the regular expressions must match the template prebuild
  // really copies, not only the excerpt above.
  it('matches the android/app/build.gradle of the installed Expo template', () => {
    const real = templateFile('package/android/app/build.gradle');
    expect(real).toContain(TEMPLATE.split('\n').slice(0, 16).join('\n'));
    const out = applyReleaseSigning(real);
    expect(out).toContain('// ovp-release-signing');
    expect(out).toContain(RELEASE_LINE);
  });
});
