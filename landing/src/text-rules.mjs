// landing/src/text-rules.mjs: words the page must and must not say.
// Shared by the page (the preview banner) and landing/check-text.mjs.
// Plain JavaScript so the checks run with node alone.

/** The preview banner: on every dist-preview page, never on a dist page. */
export const PREVIEW_BANNER = {
  fa: 'پیش‌نمایش: این فایل‌ها واقعی نیستند.',
  en: 'Preview: these files are not real.',
};

/**
 * Claims the page never makes (docs/threat-model/threat-model-v1.md §2;
 * on a computer Daal is a system proxy, not a VPN).
 */
export const BANNED_CLAIMS = [
  /anonym/i,
  /untraceable/i,
  /invisible/i,
  /unblockable/i,
  /cannot be blocked/i,
  /military[- ]grade/i,
  /privacy[- ]first/i,
  /whole[- ](device|computer|phone)/i,
  /full[- ]device/i,
  /VPN client/i,
  /like a VPN/i,
  /ناشناس/,
  /نامرئی/,
  /غیرقابل[ ‌]?(فیلتر|ردیابی|مسدود)/,
  /ردیابی[ ‌]?نمی[ ‌]?شو/,
];

/**
 * The page's own honest negations, the only places a banned word may
 * appear. Exact text; anything else that matches a ban fails.
 */
export const ALLOWED_NEGATIONS = [
  'It does not make you anonymous.',
  'شما را ناشناس نمی‌کند.',
];

/** Persian the page never writes (docs/style/farsi.md). */
export const PERSIAN_BANS = [
  [/بزن/, '«بزنید» in any form: use «انتخاب کنید» or no gesture'],
  [/رایانه/, '«رایانه»: write «کامپیوتر»'],
  [/[يك]/, 'Arabic ي or ك: use ی and ک'],
  [/می[‌ ]?باشد/, 'bookish «می‌باشد»'],
  [/نمایید/, 'bookish «نمایید»'],
  [/(^|[\s«(])جهت\s/, 'bookish «جهت»'],
  [/(^|[\s«(])توسط(\s|$)/, 'bookish «توسط»'],
  [/(^|[\s«(])گردید/, 'bookish «گردید»'],
  [/(^|[\s«(])ن?می [آ-ی]/, '«می »/«نمی » with a space: write a ZWNJ (می‌، نمی‌)'],
  [/[آ-ی] (ها|های|هایی)([\s.،؛:)»]|$)/, '«ها» after a space: write a ZWNJ (فایل‌ها)'],
  [/از (راه )?دال رد/, '«از دال رد می‌شوند» also reads as "are rejected": write «با دال وصل می‌شوند» or «از راه دال می‌روند»'],
  [/[0-9۰-۹]بیتی/, 'a number run into «بیتی»: write «۶۴ بیتی»'],
];

/** Personal data and server details that never go on the page. */
export const PERSONAL_DATA = [
  [/\b(?:25[0-5]|2[0-4]\d|1?\d?\d)(?:\.(?:25[0-5]|2[0-4]\d|1?\d?\d)){3}\b/g, 'an IPv4 address'],
  [/\b(?:[0-9a-f]{1,4}:){3,7}[0-9a-f]{1,4}\b/gi, 'an IPv6 address'],
  [/daal1[a-z0-9]{6,}/gi, 'a Daal address'],
  [/\b[0-9a-f]{64}\b/gi, 'a 64-character hash'],
  [/\b[a-z0-9-]+\.(?:your-server\.de|hetzner\.cloud|clients\.your-server\.de|sslip\.io|nip\.io|trycloudflare\.com)\b/gi, 'a server host name'],
];

/** IPv4 literals the page may show: the local proxy address. */
export const ALLOWED_IPV4 = ['127.0.0.1'];
