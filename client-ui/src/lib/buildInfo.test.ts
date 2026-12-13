// The version line carries the build's short commit id (decision 24).
import { describe, expect, it } from 'vitest';
import { cleanCommit, versionWithCommit } from './buildInfo';

describe('version line', () => {
    it('shows the version and the short commit id', () => {
        expect(versionWithCommit('0.3.0', '676b630')).toBe('0.3.0 (676b630)');
        expect(versionWithCommit('0.3.0', '676b630-dirty')).toBe('0.3.0 (676b630-dirty)');
    });
    it('shows a build from candidate word lists as a test build', () => {
        expect(versionWithCommit('0.3.0', '676b630-test')).toBe('0.3.0 (676b630-test)');
        expect(versionWithCommit('0.3.0', '676b630-dirty-test')).toBe('0.3.0 (676b630-dirty-test)');
        expect(cleanCommit('676b630-test-dirty')).toBe('');
        expect(cleanCommit('676b630-tests')).toBe('');
    });
    it('shows a field-test build with its -ft mark', () => {
        expect(versionWithCommit('0.3.0', '676b630-ft')).toBe('0.3.0 (676b630-ft)');
        expect(cleanCommit('676b630-dirty-ft')).toBe('676b630-dirty-ft');
        expect(cleanCommit('676b630-dirty-test-ft')).toBe('676b630-dirty-test-ft');
        expect(cleanCommit('676b630-ft-dirty')).toBe('');
        expect(cleanCommit('676b630-ft-test')).toBe('');
        expect(cleanCommit('676b630-ftx')).toBe('');
        expect(cleanCommit('676b630-ft-ft')).toBe('');
    });
    it('shows the version alone when the build did not say', () => {
        expect(versionWithCommit('0.3.0', '')).toBe('0.3.0');
        expect(versionWithCommit('0.3.0', undefined)).toBe('0.3.0');
    });
    it('never shows something that is not a short commit id', () => {
        expect(cleanCommit('HEAD')).toBe('');
        expect(cleanCommit('676b630; rm -rf')).toBe('');
        expect(cleanCommit('676B630')).toBe('');
        expect(cleanCommit(' 676b630\n')).toBe('676b630');
        expect(versionWithCommit('', '676b630')).toBe('');
    });
});
