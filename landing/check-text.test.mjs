// node --test landing/check-text.test.mjs
// The page sources follow the text rules (no build needed). build.mjs runs
// the same rules on the built pages.
import test from 'node:test';
import assert from 'node:assert/strict';
import { checkSources, claimProblems, persianProblems, personalDataProblems, pageText } from './check-text.mjs';

test('the page sources follow the text rules', () => {
  assert.deepEqual(checkSources(), []);
});

test('banned claims are caught, the honest negations are not', () => {
  assert.notDeepEqual(claimProblems('Daal keeps you anonymous.'), []);
  assert.notDeepEqual(claimProblems('An unblockable, military-grade VPN client.'), []);
  assert.notDeepEqual(claimProblems('دال شما را ناشناس می‌کند.'), []);
  assert.deepEqual(claimProblems('It does not make you anonymous.'), []);
  assert.deepEqual(claimProblems('شما را ناشناس نمی‌کند.'), []);
});

test('the Persian rules', () => {
  assert.notDeepEqual(persianProblems('روی اتصال بزنید.'), []);
  assert.notDeepEqual(persianProblems('این رایانه'), []);
  assert.notDeepEqual(persianProblems('فايل'), []);
  assert.notDeepEqual(persianProblems('وصل می شود'), []);
  assert.notDeepEqual(persianProblems('وصل نمی شود'), []);
  assert.notDeepEqual(persianProblems('این فایل ها'), []);
  assert.notDeepEqual(persianProblems('این برنامه می‌باشد'), []);
  assert.deepEqual(persianProblems('فایل‌ها وصل می‌شوند و «انتخاب کنید».'), []);
});

test('personal data is caught', () => {
  assert.notDeepEqual(personalDataProblems('server 203.0.113.7'), []);
  assert.notDeepEqual(personalDataProblems('2001:db8:1:2::'), []);
  assert.notDeepEqual(personalDataProblems('daal1qqqqqqqqqqqq'), []);
  assert.notDeepEqual(personalDataProblems('a'.repeat(64)), []);
  assert.deepEqual(personalDataProblems('a'.repeat(64), new Set(['a'.repeat(64)])), []);
  assert.deepEqual(personalDataProblems('127.0.0.1:PORT, version 0.3.0, Ubuntu 22.04'), []);
});

test('page text includes the title and meta text', () => {
  const t = pageText('<html><head><title>Hi</title><meta name="description" content="privacy-first"/></head><body><p>x &amp; y</p></body></html>');
  assert.match(t, /Hi/);
  assert.match(t, /privacy-first/);
  assert.match(t, /x & y/);
});
