// The page's two languages. Every page is one component that holds both
// texts side by side, so the Persian and English pages have the same
// sections and steps by construction (landing/check-text.test.mjs checks
// the built pages too).

import { createContext, useContext, type ReactNode } from 'react';

export type Lang = 'fa' | 'en';
export const LANGS: Lang[] = ['fa', 'en'];

const LangContext = createContext<Lang>('fa');
export const LangProvider = LangContext.Provider;

export function useLang(): Lang {
  return useContext(LangContext);
}

/** Both texts; the page's language picks one. */
export function T({ fa, en }: { fa: ReactNode; en: ReactNode }) {
  return <>{useLang() === 'fa' ? fa : en}</>;
}

/** A plain string in the page's language (titles, attributes). */
export function tr(lang: Lang, fa: string, en: string): string {
  if (!fa.trim() || !en.trim()) throw new Error(`a text is missing its ${fa.trim() ? 'English' : 'Persian'}: ${fa || en}`);
  return lang === 'fa' ? fa : en;
}

const FA_DIGITS = '۰۱۲۳۴۵۶۷۸۹';

/** Persian digits for prose. Hashes, commands and file names keep Latin digits. */
export function faDigits(s: string | number): string {
  return String(s).replace(/[0-9]/g, (d) => FA_DIGITS[Number(d)]);
}

/** A number in the page's language. */
export function num(lang: Lang, n: number | string): string {
  return lang === 'fa' ? faDigits(n) : String(n);
}
