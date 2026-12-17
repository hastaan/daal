// landing/src/size.mjs: a file's size as the page shows it. Plain
// JavaScript so check-downloads.test.mjs can test it with node alone.
//
// Binary megabytes (bytes / 1024 / 1024), labelled "MB" / «مگابایت»:
// that is what Windows (Explorer, the download prompt) and browsers'
// download lists show, so the number on the card is the number people see
// while downloading. Whole megabytes, never less than 1.

const FA_DIGITS = '۰۱۲۳۴۵۶۷۸۹';

/** Whole binary megabytes, at least 1. */
export function megabytes(bytes) {
  return Math.max(1, Math.round(bytes / 1024 / 1024));
}

/** "29 MB" / «۲۹ مگابایت». */
export function formatSize(bytes, lang) {
  const mb = String(megabytes(bytes));
  return lang === 'fa' ? `${mb.replace(/[0-9]/g, (d) => FA_DIGITS[Number(d)])} مگابایت` : `${mb} MB`;
}
