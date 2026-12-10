// node --test landing/check-downloads.test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { checkCatalog } from './check-downloads.mjs';

const apk = {
  platform: 'android',
  name: 'daal-0.3.0-abc1234-arm64.apk',
  label: 'Android phones',
  bytes: 41000000,
  sha256: 'a'.repeat(64),
  built: '2026-12-09',
};
const release = { tagName: 'v0.3.0', isDraft: false, assets: [{ name: apk.name, size: apk.bytes }] };

test('the catalog in the tree may be published', () => {
  const catalog = JSON.parse(readFileSync(new URL('./src/published.json', import.meta.url), 'utf8'));
  assert.deepEqual(checkCatalog(catalog), []);
});

test('an empty catalog offers nothing and is valid', () => {
  assert.deepEqual(checkCatalog({ tag: '', files: [] }), []);
  assert.notDeepEqual(checkCatalog({ tag: 'v0.1.0', files: [] }), []);
});

test('a desktop file from before 2026-08-18 is refused', () => {
  const old = { ...apk, platform: 'windows', name: 'Daal_0.1.0_x64-setup.exe', built: '2026-05-29' };
  const p = checkCatalog({ tag: 'v0.1.0', files: [old] });
  assert.ok(p.some((s) => s.includes('before 2026-08-18')), p.join('\n'));
});

test('desktop and iOS files are refused: they carry no traffic', () => {
  for (const platform of ['linux', 'windows', 'macos', 'ios']) {
    const p = checkCatalog({ tag: 'v0.3.0', files: [{ ...apk, platform, built: '2026-12-09' }] });
    assert.ok(p.some((s) => s.includes('carries no traffic')), platform);
  }
});

test('an Android file with size, hash and date passes', () => {
  assert.deepEqual(checkCatalog({ tag: 'v0.3.0', files: [apk] }), []);
  assert.deepEqual(checkCatalog({ tag: 'v0.3.0', files: [apk] }, release), []);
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
