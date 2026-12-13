// Pins how the real storage adapter drives expo-file-system (review M4). The
// native behaviour itself is a device row (docs/verification/p4-app.md 23.4).
import { fileStorage } from '../download';

const mockLog: string[] = [];

jest.mock('expo-file-system', () => {
  class Directory {
    uri: string;
    constructor(...parts: { uri: string }[] | string[]) {
      this.uri = (parts as (string | { uri: string })[]).map((p) => (typeof p === 'string' ? p : p.uri)).join('/');
    }
    get exists() {
      mockLog.push(`dir.exists ${this.uri}`);
      return true;
    }
    create(options: unknown) {
      mockLog.push(`dir.create ${this.uri} ${JSON.stringify(options)}`);
    }
    delete() {
      mockLog.push(`dir.delete ${this.uri}`);
    }
  }
  class File {
    uri: string;
    private alive = false;
    constructor(...parts: (string | { uri: string })[]) {
      this.uri = parts.map((p) => (typeof p === 'string' ? p : p.uri)).join('/');
    }
    create(options: unknown) {
      this.alive = true;
      mockLog.push(`file.create ${this.uri} ${JSON.stringify(options)}`);
    }
    open(mode: string) {
      mockLog.push(`file.open ${mode}`);
      return {
        writeBytes: async (b: Uint8Array) => {
          mockLog.push(`write ${b.length}`);
        },
        close: () => {
          mockLog.push('handle.close');
        },
      };
    }
    get exists() {
      return this.alive;
    }
    delete() {
      this.alive = false;
      mockLog.push('file.delete');
    }
    async digest(algorithm: string) {
      mockLog.push(`file.digest ${algorithm}`);
      return 'ab'.repeat(32);
    }
    get contentUri() {
      return `content://test/${this.uri}`;
    }
  }
  return { Directory, File, FileMode: { WriteOnly: 'w' }, Paths: { cache: { uri: 'file:///cache' } } };
});

beforeEach(() => {
  mockLog.length = 0;
});

describe('fileStorage', () => {
  it('creates the file in the cache updates directory, writes, closes before hashing, then deletes', async () => {
    const file = fileStorage.create('app.apk');
    await file.write(new Uint8Array(3));
    file.close();
    expect(await file.sha256()).toBe('ab'.repeat(32));
    expect(file.contentUri).toBe('content://test/file:///cache/updates/app.apk');
    file.delete();
    file.delete(); // twice is safe
    expect(mockLog).toEqual([
      'dir.create file:///cache/updates {"intermediates":true,"idempotent":true}',
      'file.create file:///cache/updates/app.apk {"overwrite":true}',
      'file.open w',
      'write 3',
      'handle.close',
      'file.digest SHA-256',
      'file.delete',
    ]);
  });

  it('closes the handle when a file is deleted before it was closed', () => {
    fileStorage.create('app.apk').delete();
    expect(mockLog.slice(-2)).toEqual(['handle.close', 'file.delete']);
  });

  it('clears the whole updates directory', () => {
    fileStorage.clear();
    expect(mockLog).toEqual(['dir.exists file:///cache/updates', 'dir.delete file:///cache/updates']);
  });
});
