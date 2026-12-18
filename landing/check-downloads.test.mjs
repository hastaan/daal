// node --test landing/check-downloads.test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { checkCatalog, WORKING_PLATFORMS } from './check-downloads.mjs';
import { KINDS, linuxReady, windowsReady } from './src/kinds.mjs';
import { formatSize, megabytes } from './src/size.mjs';

const apk = {
  platform: 'android',
  kind: 'apk-arm64',
  name: 'daal-0.3.0-abc1234-arm64.apk',
  label: 'Android phones',
  bytes: 41000000,
  sha256: 'a'.repeat(64),
  built: '2026-12-09',
};
const deb = {
  platform: 'linux',
  kind: 'deb',
  name: 'Daal_0.3.0_amd64.deb',
  label: 'Linux, Debian and Ubuntu',
  bytes: 29844412,
  sha256: 'b'.repeat(64),
  built: '2026-12-17',
  commit: 'abc1234',
};
const win = {
  platform: 'windows',
  kind: 'win-full',
  name: 'Daal_0.3.0_x64-setup-full.exe',
  label: 'Windows 10 and 11, offline installer',
  bytes: 160000000,
  sha256: 'c'.repeat(64),
  built: '2026-12-17',
  commit: 'abc1234',
};
const both = { windows: true, linux: true };
const release = { tagName: 'v0.3.0', isDraft: false, assets: [{ name: apk.name, size: apk.bytes }] };
const has = (p, s) => p.some((x) => x.includes(s));

test('the catalog in the tree may be published, and is never the preview', () => {
  // Empty until the release exists; the release commit fills it, and this
  // test still holds then.
  const catalog = JSON.parse(readFileSync(new URL('./src/published.json', import.meta.url), 'utf8'));
  assert.deepEqual(checkCatalog(catalog), []);
  assert.ok(!('fixture' in catalog), 'published.json never carries the preview marker');
});

test('an empty catalog offers nothing and is valid', () => {
  assert.deepEqual(checkCatalog({ tag: '', files: [] }), []);
  assert.notDeepEqual(checkCatalog({ tag: 'v0.1.0', files: [] }), []);
});

test('a desktop file from before 2026-08-18 is refused', () => {
  const old = { ...win, name: 'Daal_0.1.0_x64-setup-full.exe', built: '2026-05-29' };
  const p = checkCatalog({ tag: 'v0.1.0', files: [old] }, undefined, { windows: true });
  assert.ok(has(p, 'before 2026-08-18'), p.join('\n'));
  const p2 = checkCatalog({ tag: 'v0.3.0', files: [{ ...deb, built: '2026-08-01' }] }, undefined, both);
  assert.ok(has(p2, 'before 2026-08-18'), p2.join('\n'));
});

test('a desktop file from before proxy mode (2026-12-16) is refused', () => {
  const p = checkCatalog({ tag: 'v0.3.0', files: [{ ...deb, built: '2026-10-01' }] }, undefined, both);
  assert.ok(has(p, 'before proxy mode'), p.join('\n'));
  const pw = checkCatalog({ tag: 'v0.3.0', files: [{ ...win, built: '2026-10-01' }] }, undefined, { windows: true });
  assert.ok(has(pw, 'before proxy mode'), pw.join('\n'));
});

test('macOS and iOS files are refused: they carry no traffic', () => {
  for (const platform of ['macos', 'ios']) {
    const p = checkCatalog({ tag: 'v0.3.0', files: [{ ...apk, platform, built: '2026-12-17' }] });
    assert.ok(has(p, 'carries no traffic'), platform);
  }
});

test('Linux waits for a relay walk of the packaged files; then each kind passes', () => {
  assert.equal(linuxReady(), false, 'set LINUX_PACKAGE_WALKED only with the walk recorded; then update this test');
  assert.ok(!WORKING_PLATFORMS.includes('linux'));
  const p = checkCatalog({ tag: 'v0.3.0', files: [deb] });
  assert.ok(has(p, 'Linux packages are not walked'), p.join('\n'));
  const files = [
    deb,
    { ...deb, kind: 'rpm', name: 'Daal-0.3.0-1.x86_64.rpm', sha256: 'd'.repeat(64) },
    { ...deb, kind: 'appimage', name: 'Daal_0.3.0_amd64.AppImage', sha256: 'e'.repeat(64) },
  ];
  assert.deepEqual(checkCatalog({ tag: 'v0.3.0', files }, undefined, { linux: true }), []);
});

test('a desktop file names a clean commit', () => {
  for (const commit of [undefined, '', 'abc1234-dirty', 'not-hex']) {
    const p = checkCatalog({ tag: 'v0.3.0', files: [{ ...deb, commit }] }, undefined, both);
    assert.ok(has(p, '"commit" must be'), String(commit));
  }
  assert.deepEqual(checkCatalog({ tag: 'v0.3.0', files: [apk] }), [], 'an APK name carries its commit already');
});

test('Windows: a relay connect on Windows is recorded, so both installers pass', () => {
  assert.equal(windowsReady(), true, 'WINDOWS_CONNECT_WALKED holds the date of the recorded walk');
  assert.ok(WORKING_PLATFORMS.includes('windows'));
  const small = { ...win, kind: 'win-small', name: 'Daal_0.3.0_x64-setup.exe', sha256: 'f'.repeat(64) };
  assert.deepEqual(checkCatalog({ tag: 'v0.3.0', files: [win, small] }), []);
  // The gate itself still holds: without the walk, Windows files are refused.
  const p = checkCatalog({ tag: 'v0.3.0', files: [win] }, undefined, { windows: false });
  assert.ok(has(p, 'no connect through a relay on Windows'), p.join('\n'));
});

test('an Android file with size, hash and date passes', () => {
  assert.deepEqual(checkCatalog({ tag: 'v0.3.0', files: [apk] }), []);
  assert.deepEqual(checkCatalog({ tag: 'v0.3.0', files: [apk] }, release), []);
  const arm32 = { ...apk, kind: 'apk-arm32', name: 'daal-0.3.0-abc1234-arm32.apk' };
  assert.deepEqual(checkCatalog({ tag: 'v0.3.0', files: [apk, arm32] }), []);
});

test('a file cannot pass as another platform or kind', () => {
  const exe = { ...apk, name: 'Daal_0.3.0_x64-setup-full.exe' };
  assert.ok(has(checkCatalog({ tag: 'v0.3.0', files: [exe] }), 'named like'));
  const debAsApk = { ...deb, kind: 'apk-arm64' };
  assert.ok(has(checkCatalog({ tag: 'v0.3.0', files: [debAsApk] }, undefined, both), 'is a android file'));
  assert.ok(has(checkCatalog({ tag: 'v0.3.0', files: [{ ...apk, kind: undefined }] }), '"kind" must be one of'));
  assert.ok(has(checkCatalog({ tag: 'v0.3.0', files: [{ ...apk, kind: 'apk' }] }), '"kind" must be one of'));
  assert.ok(has(checkCatalog({ tag: 'v0.3.0', files: [{ ...apk, kind: 'toString' }] }), '"kind" must be one of'));
});

test('field-test, candidate-word and dirty APKs are refused', () => {
  for (const name of ['daal-0.3.0-abc1234-ft-arm64.apk', 'daal-0.3.0-abc1234-test-arm64.apk', 'daal-0.3.0-abc1234-dirty-arm64.apk']) {
    const p = checkCatalog({ tag: 'v0.3.0', files: [{ ...apk, name }] });
    assert.ok(has(p, 'never for people'), name);
  }
});

test('the version in a file name must be the tag', () => {
  assert.ok(has(checkCatalog({ tag: 'v0.3.1', files: [apk] }), 'named like'));
  assert.ok(has(checkCatalog({ tag: 'v0.3.0', files: [{ ...deb, name: 'Daal_0.2.9_amd64.deb' }] }, undefined, both), 'named like'));
});

test('one file per kind', () => {
  const again = { ...apk, name: 'daal-0.3.0-def5678-arm64.apk', sha256: '1'.repeat(64) };
  assert.ok(has(checkCatalog({ tag: 'v0.3.0', files: [apk, again] }), 'one per kind'));
});

test('the preview catalog is refused', () => {
  assert.ok(has(checkCatalog({ fixture: true, tag: 'v0.3.0', files: [apk] }), 'preview catalog'));
  const fixture = JSON.parse(readFileSync(new URL('./fixtures/catalog.preview.json', import.meta.url), 'utf8'));
  assert.ok(has(checkCatalog(fixture), 'preview catalog'));
  // Apart from that marker (and the Windows and Linux walks), the fixture
  // follows every rule, so the preview shows what a real catalog can hold.
  assert.deepEqual(checkCatalog({ ...fixture, fixture: false }, undefined, both), []);
});

test('every kind has a name pattern that matches its example', () => {
  for (const [kind, k] of Object.entries(KINDS)) {
    assert.ok(k.name('0.3.0').test(k.example('0.3.0')), kind);
    assert.ok(!k.name('0.3.0').test(k.example('0.3.1')), kind);
  }
});

test('a missing hash, size or date is refused', () => {
  assert.notDeepEqual(checkCatalog({ tag: 'v0.3.0', files: [{ ...apk, sha256: '' }] }), []);
  assert.notDeepEqual(checkCatalog({ tag: 'v0.3.0', files: [{ ...apk, bytes: 0 }] }), []);
  assert.notDeepEqual(checkCatalog({ tag: 'v0.3.0', files: [{ ...apk, built: 'yesterday' }] }), []);
  assert.notDeepEqual(checkCatalog({ tag: '0.3.0', files: [apk] }), []);
});

test('the linked release must exist, be public and hold every file', () => {
  assert.ok(checkCatalog({ tag: 'v0.3.0', files: [apk] }, null).some((s) => s.includes('not found')));
  assert.ok(checkCatalog({ tag: 'v0.3.0', files: [apk] }, { ...release, tagName: 'v0.2.0' }).some((s) => s.includes('not found')));
  assert.ok(checkCatalog({ tag: 'v0.3.0', files: [apk] }, { ...release, isDraft: true }).some((s) => s.includes('draft')));
  assert.ok(checkCatalog({ tag: 'v0.3.0', files: [apk] }, { ...release, assets: [] }).some((s) => s.includes('is not in release')));
  assert.ok(
    checkCatalog({ tag: 'v0.3.0', files: [apk] }, { ...release, assets: [{ name: apk.name, size: 1 }] }).some((s) => s.includes('bytes published')),
  );
});

test('sizes are binary megabytes, as Windows and browsers show them', () => {
  const MiB = 1024 * 1024;
  // 30,313,455 bytes is "30 MB" in decimal units but 28.9 MiB: Windows and
  // a browser's download list say 28.9 MB, so the card says 29.
  assert.equal(megabytes(30313455), 29);
  assert.equal(formatSize(30313455, 'en'), '29 MB');
  assert.equal(formatSize(30313455, 'fa'), '۲۹ مگابایت');
  assert.equal(formatSize(318815215, 'en'), '304 MB');
  assert.equal(formatSize(318815215, 'fa'), '۳۰۴ مگابایت');
  // Whole megabytes, rounded half up, never 0.
  assert.equal(megabytes(100 * MiB), 100);
  assert.equal(megabytes(100.5 * MiB), 101);
  assert.equal(megabytes(100.49 * MiB), 100);
  assert.equal(formatSize(1, 'en'), '1 MB');
  assert.equal(formatSize(0, 'fa'), '۱ مگابایت');
  assert.equal(formatSize(1000 * MiB, 'fa'), '۱۰۰۰ مگابایت');
});
