// The download cards. One card per platform with files, the main file
// (from its kind, src/kinds.mjs) as the button, the others in a fold.
// The visible labels are written here in both languages; the catalog's
// own "label" is a note for the release only.

import type { ReactNode } from 'react';
import type { Kind, Platform } from './kinds.mjs';
import { CATALOG, RELEASE_PAGE_URL, downloadUrl, filesFor, formatSize, hasDownloads, shownPlatforms, type DownloadFile } from './catalog';
import { T, faDigits, tr, useLang, type Lang } from './lang';
import { A, FakesLine, Note } from './ui';

const PLATFORM_NAME: Record<Platform, [string, string]> = {
  android: ['اندروید', 'Android'],
  windows: ['ویندوز', 'Windows'],
  linux: ['لینوکس', 'Linux'],
};

/** What each kind is for, in a few words. */
const KIND_TEXT: Record<Kind, [string, string]> = {
  'apk-arm64': ['بیشتر گوشی‌ها', 'Most phones'],
  'apk-arm32': ['گوشی‌های قدیمی‌تر، اگر فایل اول نصب نشد', 'Older phones, if the first one does not install'],
  'win-full': ['بدون اینترنت نصب می‌شود', 'Installs without internet'],
  'win-small': ['کم‌حجم‌تر. فقط برای ویندوز ۱۱ به‌روز.', 'Smaller. Only for an up-to-date Windows 11.'],
  deb: ['Ubuntu، Debian، Mint', 'Ubuntu, Debian, Mint'],
  rpm: ['Fedora (هنوز امتحان نشده)', 'Fedora (not tested yet)'],
  appimage: ['بدون نصب', 'No install'],
};

/** The line under each card's title: what it runs on. */
function needs(platform: Platform): ReactNode {
  switch (platform) {
    case 'android':
      return <T fa="اندروید ۷ یا جدیدتر" en="Android 7 or newer" />;
    case 'windows':
      return (
        <T
          fa="ویندوز ۱۰ و ۱۱، ۶۴ بیتی. برای ویندوز ۳۲ بیتی نسخه‌ای نیست."
          en="Windows 10 and 11, 64-bit. No 32-bit Windows."
        />
      );
    case 'linux':
      return <T fa="۶۴ بیتی، Ubuntu 22.04 یا Debian 12 یا جدیدتر" en="64-bit, Ubuntu 22.04 / Debian 12 or newer" />;
  }
}

const GUIDE: Record<Platform, 'install/android' | 'install/windows' | 'install/linux'> = {
  android: 'install/android',
  windows: 'install/windows',
  linux: 'install/linux',
};

function sizeAndVersion(f: DownloadFile, lang: Lang): string {
  const v = CATALOG.tag.replace(/^v/, '');
  // Persian prose: Persian digits and the Persian separator (۰٫۳٫۰); the
  // file name under it keeps the Latin version.
  return lang === 'fa'
    ? `${formatSize(f.bytes, lang)} · نسخهٔ ${faDigits(v).replace(/\./g, '٫')}`
    : `${formatSize(f.bytes, lang)} · version ${v}`;
}

/** The SHA-256 (and, in English, the build date), in a fold, left to right. */
export function HashFold({ file }: { file: DownloadFile }) {
  const lang = useLang();
  return (
    <details className="hash">
      <summary>SHA-256</summary>
      <div className="fold-body">
        <p className="hash-value" dir="ltr" translate="no">
          {file.sha256}
        </p>
        <p className="hash-meta" dir="ltr" translate="no">
          {lang === 'fa' ? file.name : `${file.name} · ${file.built}`}
        </p>
        <p>
          <A to="verify">
            <T fa="چطور بررسی کنم؟" en="How to check it" />
          </A>
        </p>
      </div>
    </details>
  );
}

function FileButton({ file, main }: { file: DownloadFile; main: boolean }) {
  const lang = useLang();
  const [fa, en] = KIND_TEXT[file.kind];
  return (
    <div className={main ? 'file file-main' : 'file'}>
      <a className={main ? 'btn' : 'btn btn-2'} href={downloadUrl(file)} rel="noopener noreferrer">
        <span className="btn-line">
          <T fa="دانلود" en="Download" />
          {' · '}
          {tr(lang, fa, en)}
        </span>
        <span className="btn-meta">{sizeAndVersion(file, lang)}</span>
        <span className="btn-file" translate="no">
          <bdi dir="ltr">{file.name}</bdi>
        </span>
      </a>
      <HashFold file={file} />
    </div>
  );
}

export function DownloadCard({
  platform,
  guideLink = true,
  level = 3,
}: {
  platform: Platform;
  guideLink?: boolean;
  /** The card title's heading level: h3 under the home page's h2, h2 on an install page. */
  level?: 2 | 3;
}) {
  const lang = useLang();
  const files = filesFor(platform);
  if (files.length === 0) return null;
  const [main, ...others] = files;
  const [fa, en] = PLATFORM_NAME[platform];
  return (
    <section className="card dl" aria-labelledby={`dl-${platform}`}>
      {level === 2 ? <h2 id={`dl-${platform}`}>{tr(lang, fa, en)}</h2> : <h3 id={`dl-${platform}`}>{tr(lang, fa, en)}</h3>}
      <p className="note">{needs(platform)}</p>
      <FileButton file={main} main />
      {others.length > 0 && (
        <details className="others">
          <summary>
            <T fa="فایل‌های دیگر" en="Other files" />
          </summary>
          <div className="fold-body">
            {others.map((f) => (
              <FileButton key={f.name} file={f} main={false} />
            ))}
          </div>
        </details>
      )}
      {platform !== 'android' && (
        <p className="note">
          <T
            fa="برای وصل شدن. راه‌اندازی سرور فقط با برنامهٔ اندروید پشتیبانی می‌شود."
            en="For connecting. Setting up servers is supported on Android only."
          />
        </p>
      )}
      {guideLink && (
        <p>
          <A to={GUIDE[platform]}>
            <T fa="راهنمای نصب" en="How to install" />
          </A>
        </p>
      )}
    </section>
  );
}

/** The downloads section of the home page. */
export function Downloads() {
  return (
    <section id="downloads" aria-labelledby="downloads-title">
      <h2 id="downloads-title">
        <T fa="دانلود" en="Download" />
      </h2>
      {!hasDownloads() ? (
        <p>
          <T
            fa="فعلاً فایلی اینجا نیست. دال را از کسی بگیرید که به شما کمک می‌کند."
            en="No downloads here yet. Get Daal from the person helping you."
          />
        </p>
      ) : (
        <>
          <div className="cards">
            {shownPlatforms().map((p) => (
              <DownloadCard key={p} platform={p} />
            ))}
          </div>
          <FakesLine />
          <Note>
            <a href={RELEASE_PAGE_URL} rel="noopener noreferrer">
              <T fa="همهٔ فایل‌ها در GitHub" en="All files on GitHub" />
            </a>
            {' · '}
            <A to="verify">
              <T fa="بررسی فایل دانلودشده" en="Check a download" />
            </A>
          </Note>
        </>
      )}
      <Note>
        <T fa="دال برای مک و آیفون نسخه ندارد." en="No Mac or iPhone version." />
      </Note>
    </section>
  );
}

/** On an install page: this platform's card, or where to get the file. */
export function PlatformFiles({ platform }: { platform: Platform }) {
  if (filesFor(platform).length === 0) {
    return (
      <p>
        <T fa="فایل را از کسی بگیرید که به شما کمک می‌کند." en="Get the file from the person helping you." />
      </p>
    );
  }
  return (
    <>
      <DownloadCard platform={platform} guideLink={false} level={2} />
      <FakesLine />
    </>
  );
}
