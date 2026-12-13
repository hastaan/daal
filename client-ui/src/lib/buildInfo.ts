// buildInfo — which build this is, as the version line in Settings says
// it (decision 24, APP-VER).
//
// "0.3.0 (676b630)": the version from the repository's VERSION file and
// the short commit id of the tree it was built from. Every build since
// August said 0.2.0; when a person inside reports a fault, "which
// build" must have an answer even between versions, and the pilot
// papers ask them to compare this line with the build code in the chat.
//
// Both come in at build time through Vite's `define` (vite.config.ts):
// `__APP_VERSION__` and `__APP_COMMIT__`. The commit is the
// `DAAL_BUILD_COMMIT` the APK script exports (with "-dirty" when the
// tree had changes, then "-test" when it was built from candidate word
// lists), then "-ft" for a field-test build (specs/field-test-v1.md §9),
// else `git rev-parse --short=7 HEAD`, else empty.
// A build whose config does not define it shows the version alone.

/** The commit id, or '' when the build did not say. Only short hex,
 *  optionally with "-dirty", then optionally "-test" (a build from
 *  candidate word lists), then optionally "-ft" (a field-test build):
 *  anything else is not shown. */
export function cleanCommit(raw: unknown): string {
    if (typeof raw !== 'string') return '';
    const v = raw.trim();
    return /^[0-9a-f]{7,12}(-dirty)?(-test)?(-ft)?$/.test(v) ? v : '';
}

/** "0.3.0 (676b630)", or "0.3.0" when no commit is known. */
export function versionWithCommit(version: string, commit: unknown): string {
    const c = cleanCommit(commit);
    if (!version) return '';
    return c ? `${version} (${c})` : version;
}
