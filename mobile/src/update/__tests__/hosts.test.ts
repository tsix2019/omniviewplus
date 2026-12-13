import { isGitHubDownloadUrl, mayFollowRedirect, parseHttpUrl, resolveLocation } from '../hosts';

describe('parseHttpUrl', () => {
  it('parses http(s) URLs with a host and optional port', () => {
    expect(parseHttpUrl('https://GitHub.com/a/b?x=1')).toEqual({
      scheme: 'https',
      host: 'github.com',
      port: '',
      origin: 'https://github.com',
      rest: '/a/b?x=1',
    });
    expect(parseHttpUrl('http://10.0.0.2:8080')).toMatchObject({ origin: 'http://10.0.0.2:8080', rest: '' });
    expect(parseHttpUrl('https://[fd00::1]:8443/x')).toMatchObject({ host: '[fd00::1]', port: '8443' });
  });

  it('refuses user information, other schemes, bad hosts and whitespace', () => {
    for (const bad of [
      'https://user:pw@github.com/x',
      'https://github.com@evil.example/x',
      'ftp://github.com/x',
      'github.com/x',
      '//github.com/x',
      'https://',
      'https://-x.example/',
      'https://x.example:70000/',
      'https://git hub.com/',
      'https://github.com/a b',
      'https://github.com\\@evil.example/',
      'https://github.com/\n',
    ]) {
      expect(parseHttpUrl(bad)).toBeNull();
    }
  });
});

describe('isGitHubDownloadUrl', () => {
  it('accepts https links on GitHub download hosts only', () => {
    expect(isGitHubDownloadUrl('https://github.com/tsix2019/omniviewplus/releases/download/v0.6.0/SHA256SUMS')).toBe(true);
    expect(isGitHubDownloadUrl('https://objects.githubusercontent.com/x')).toBe(true);
    expect(isGitHubDownloadUrl('https://release-assets.githubusercontent.com/x')).toBe(true);
    expect(isGitHubDownloadUrl('http://github.com/x')).toBe(false);
    expect(isGitHubDownloadUrl('https://github.com.evil.example/x')).toBe(false);
    expect(isGitHubDownloadUrl('https://evilgithub.com/x')).toBe(false);
    expect(isGitHubDownloadUrl('https://githubusercontent.com/x')).toBe(false);
    // Hosts that serve user content are not release storage (review M3).
    expect(isGitHubDownloadUrl('https://raw.githubusercontent.com/x')).toBe(false);
    expect(isGitHubDownloadUrl('https://gist.githubusercontent.com/x')).toBe(false);
    expect(isGitHubDownloadUrl('https://user-images.githubusercontent.com/x')).toBe(false);
    expect(isGitHubDownloadUrl('https://x.githubusercontent.com.evil.example/x')).toBe(false);
  });
});

describe('mayFollowRedirect', () => {
  const gh = 'https://github.com/tsix2019/omniviewplus/releases/download/v0.6.0/app.apk';
  const mirror = 'https://mirror.example.com/https://github.com/x/app.apk';

  it('follows GitHub to its storage host', () => {
    expect(mayFollowRedirect(gh, 'https://release-assets.githubusercontent.com/abc?sig=1')).toBe(true);
    expect(mayFollowRedirect(gh, 'https://github.com/other')).toBe(true);
  });

  it('refuses other hosts and downgrades to http', () => {
    expect(mayFollowRedirect(gh, 'https://evil.example/app.apk')).toBe(false);
    expect(mayFollowRedirect(gh, 'http://objects.githubusercontent.com/x')).toBe(false);
    expect(mayFollowRedirect(gh, 'not a url')).toBe(false);
  });

  it('lets a mirror redirect within itself or to GitHub, never to a third host', () => {
    expect(mayFollowRedirect(mirror, 'https://mirror.example.com/cache/app.apk')).toBe(true);
    expect(mayFollowRedirect(mirror, 'https://objects.githubusercontent.com/x')).toBe(true);
    expect(mayFollowRedirect(mirror, 'https://cdn.example.net/app.apk')).toBe(false);
    expect(mayFollowRedirect(mirror, 'https://mirror.example.com:444/app.apk')).toBe(false);
  });
});

describe('resolveLocation', () => {
  it('resolves absolute URLs and absolute paths only', () => {
    expect(resolveLocation('https://github.com/a', 'https://objects.githubusercontent.com/b')).toBe(
      'https://objects.githubusercontent.com/b',
    );
    expect(resolveLocation('https://mirror.example.com:8443/a', '/b?c=1')).toBe('https://mirror.example.com:8443/b?c=1');
    expect(resolveLocation('https://github.com/a', '//evil.example/b')).toBeNull();
    expect(resolveLocation('https://github.com/a', 'b')).toBeNull();
    expect(resolveLocation('https://github.com/a', 'javascript:alert(1)')).toBeNull();
    expect(resolveLocation('https://github.com/a', null)).toBeNull();
    expect(resolveLocation('https://github.com/a', '')).toBeNull();
  });
});
