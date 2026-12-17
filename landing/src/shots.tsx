// Screenshots in the guides. The files are in landing/shots/ (made by
// shots/make-shots.py from the clean-VM runs); build.mjs copies each one
// into assets/ with a hashed name and checks its width and height against
// this list. Pages never use a screenshot of the other language's
// installer: an English Windows dialog may show on both (Windows' own
// windows are quoted in English on the Persian pages too).

import { createContext, useContext } from 'react';
import { tr, useLang } from './lang';

export interface ShotInfo {
  /** File in landing/shots/. */
  file: string;
  width: number;
  height: number;
  /** Alt text, Persian and English. */
  alt: [string, string];
}

export const SHOTS = {
  'win-smartscreen-online-1': {
    file: 'win-smartscreen-online-1.webp',
    width: 534,
    height: 499,
    alt: [
      'پنجرهٔ Windows protected your PC، با More info و دکمهٔ Don\'t run.',
      'The “Windows protected your PC” window, with More info and Don\'t run.',
    ],
  },
  'win-smartscreen-online-2': {
    file: 'win-smartscreen-online-2.webp',
    width: 534,
    height: 499,
    alt: [
      'همان پنجره بعد از More info: ناشر Unknown publisher، با دکمه‌های Run anyway و Don\'t run.',
      'The same window after More info: publisher “Unknown publisher”, with Run anyway and Don\'t run.',
    ],
  },
  'win-smartscreen-offline': {
    file: 'win-smartscreen-offline.webp',
    width: 534,
    height: 500,
    alt: [
      'پنجرهٔ SmartScreen can\'t be reached right now، با دکمه‌های Run و Don\'t Run.',
      'The “SmartScreen can\'t be reached right now” window, with Run and Don\'t Run.',
    ],
  },
  'win-finish-en': {
    file: 'win-finish-en.webp',
    width: 499,
    height: 388,
    alt: [
      'آخرین صفحهٔ نصب.',
      'The last installer page, “Daal is installed”, with “Open Daal” and “Desktop shortcut” ticked and the Finish button.',
    ],
  },
  'win-finish-fa': {
    file: 'win-finish-fa.webp',
    width: 499,
    height: 388,
    alt: [
      'آخرین صفحهٔ نصب، «دال نصب شد»، با تیک «باز کردن دال» و «میان‌بر روی دسکتاپ» و دکمهٔ «تمام».',
      'The last installer page, in Persian.',
    ],
  },
  'win-tray-en': {
    file: 'win-tray-en.webp',
    width: 244,
    height: 196,
    alt: [
      'آیکون دال کنار ساعت و منوی آن.',
      'Daal\'s icon by the clock, opened from the ^ arrow, with its menu: Connect, Open Daal, Quit Daal.',
    ],
  },
  'win-tray-fa': {
    file: 'win-tray-fa.webp',
    width: 244,
    height: 196,
    alt: [
      'آیکون دال کنار ساعت، زیر فلش ^، با منوی آن: «اتصال»، «باز کردن دال»، «خروج از دال».',
      'Daal\'s icon by the clock and its menu, in Persian.',
    ],
  },
  'win-uninstall-en': {
    file: 'win-uninstall-en.webp',
    width: 499,
    height: 388,
    alt: [
      'صفحهٔ حذف دال.',
      'The “Uninstall Daal” page, with the box unticked and the Uninstall button.',
    ],
  },
  'win-uninstall-fa': {
    file: 'win-uninstall-fa.webp',
    width: 499,
    height: 388,
    alt: [
      'صفحهٔ «حذف دال»، با گزینهٔ تیک‌نخورده و دکمهٔ «حذف».',
      'The uninstall page, in Persian.',
    ],
  },
} satisfies Record<string, ShotInfo>;

export type ShotId = keyof typeof SHOTS;

/** Hashed addresses of the screenshots, made by build.mjs. */
export const ShotUrls = createContext<Record<string, string>>({});

/** One screenshot: lazy, with its size set so the page does not jump. */
export function Shot({ id }: { id: ShotId }) {
  const lang = useLang();
  const urls = useContext(ShotUrls);
  const s: ShotInfo = SHOTS[id];
  const src = urls[id];
  if (!src) throw new Error(`screenshot ${id} has no address (build.mjs copies landing/shots/)`);
  return (
    <p className="shot">
      <img src={src} width={s.width} height={s.height} alt={tr(lang, ...s.alt)} loading="lazy" decoding="async" />
    </p>
  );
}

/** A screenshot per language: the Persian page shows `fa`, the English one `en`. */
export function ShotLang({ fa, en }: { fa: ShotId; en: ShotId }) {
  return <Shot id={useLang() === 'fa' ? fa : en} />;
}
