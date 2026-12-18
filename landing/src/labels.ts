// The app's own words, read by key at build time, so the guides quote
// exactly what the app shows. A renamed or removed label fails the build
// instead of leaving the page out of date.
//
// The overlay is the one the app loads (client-ui/src/lib/i18n.ts):
// en.json/fa.json, then d2/desktop, d2/onboarding, d2/d2-extra, in that
// order. d2/mobile is NOT loaded by the app and not here either.
// The app shows English where a Persian value is empty; the page refuses
// instead: a Persian page never quotes an English label.
//
// labels-pending.json holds the few desktop labels that exist only on the
// unmerged desktop packaging branch.

import legacyEn from '@app-i18n/en.json';
import legacyFa from '@app-i18n/fa.json';
import desktopEn from '@app-i18n/d2/desktop.en.json';
import desktopFa from '@app-i18n/d2/desktop.fa.json';
import onboardingEn from '@app-i18n/d2/onboarding.en.json';
import onboardingFa from '@app-i18n/d2/onboarding.fa.json';
import d2ExtraEn from '@app-i18n/d2/d2-extra.en.json';
import d2ExtraFa from '@app-i18n/d2/d2-extra.fa.json';
import pendingRaw from './labels-pending.json';
import type { Lang } from './lang';

type Dict = Record<string, string>;

const APP: Record<Lang, Dict> = {
  en: { ...(legacyEn as Dict), ...(desktopEn as Dict), ...(onboardingEn as Dict), ...(d2ExtraEn as Dict) },
  fa: { ...(legacyFa as Dict), ...(desktopFa as Dict), ...(onboardingFa as Dict), ...(d2ExtraFa as Dict) },
};

const PENDING = pendingRaw as unknown as Record<string, { en: string; fa: string } | string>;

/** The app's text for `key` in `lang`, with {placeholders} filled in. */
export function label(key: string, lang: Lang, vars: Record<string, string> = {}): string {
  let text = APP[lang][key];
  if (text === undefined && key !== '_note') {
    const p = PENDING[key];
    if (p && typeof p === 'object') text = p[lang];
  }
  if (typeof text !== 'string' || text.trim() === '') {
    throw new Error(`app label ${key} has no ${lang === 'fa' ? 'Persian' : 'English'} text`);
  }
  return text.replace(/\{(\w+)\}/g, (_whole, name: string) => {
    if (!(name in vars)) throw new Error(`app label ${key}: no value for {${name}}`);
    return vars[name];
  });
}
