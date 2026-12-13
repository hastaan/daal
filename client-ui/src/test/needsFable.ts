// needsFable — keys whose Persian is still the English, on purpose: a
// stand-in waiting for a native-quality pass, listed as NEEDS-FABLE in
// docs/fable-farsi-review.md. The "Persian is not still English" checks
// skip exactly these, and only while the doc lists them: once a key is
// translated its line goes, and the check applies again.
import doc from '../../../docs/fable-farsi-review.md?raw';

export const NEEDS_FABLE: ReadonlySet<string> = new Set(
    [...doc.matchAll(/^- ([A-Za-z0-9_.]+) «[^»]*»: NEEDS-FABLE\b/gm)].map((m) => m[1]),
);
