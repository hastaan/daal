// The page shell: <html> with a static lang and dir, the head, the header
// with its links and the language switch, the footer. Rendered at build
// time; the page ships no script.

import type { ReactNode } from 'react';
import { FIXTURE, REPO_URL, hasDownloads } from './catalog';
import { LangProvider, T, tr, type Lang } from './lang';
import { BASE, asset, href, type Slug } from './site';
import { otherLang } from './ui';
import { PREVIEW_BANNER } from './text-rules.mjs';
import { ShotUrls } from './shots';

/** Hashed asset addresses, made by build.mjs. */
export interface Assets {
  css: string;
  cssFa: string;
  eagle: string;
  fontLicence: string;
  /** Screenshot id → hashed address (src/shots.tsx). */
  shots: Record<string, string>;
}

export interface PageMeta {
  slug: Slug;
  title: [string, string];
  description: [string, string];
}

/**
 * The Content-Security-Policy: nothing but this site's own stylesheets,
 * images and font; no script at all; no form. A mistake that adds an
 * outside request or a script fails in the browser, not silently.
 */
const CSP =
  "default-src 'none'; style-src 'self'; img-src 'self'; font-src 'self'; base-uri 'none'; form-action 'none'";

function Head({ lang, meta, assets, canonical }: { lang: Lang; meta: PageMeta; assets: Assets; canonical?: string }) {
  const title = tr(lang, ...meta.title);
  const description = tr(lang, ...meta.description);
  return (
    <head>
      <meta charSet="utf-8" />
      <meta name="viewport" content="width=device-width, initial-scale=1" />
      <meta httpEquiv="Content-Security-Policy" content={CSP} />
      <meta name="referrer" content="no-referrer" />
      <meta name="color-scheme" content="dark light" />
      <title>{title}</title>
      <meta name="description" content={description} />
      <meta property="og:title" content={title} />
      <meta property="og:description" content={description} />
      <meta property="og:type" content="website" />
      <meta property="og:locale" content={lang === 'fa' ? 'fa_IR' : 'en_US'} />
      <link rel="canonical" href={canonical ?? href(lang, meta.slug)} />
      <link rel="alternate" hrefLang="fa" href={href('fa', meta.slug)} />
      <link rel="alternate" hrefLang="en" href={href('en', meta.slug)} />
      <link rel="alternate" hrefLang="x-default" href={meta.slug ? href('fa', meta.slug) : BASE} />
      <link rel="icon" type="image/x-icon" href={asset('daal-favicon.ico')} />
      <link rel="icon" type="image/svg+xml" href={asset('favicon.svg')} />
      <link rel="icon" type="image/png" sizes="32x32" href={asset('daal-favicon-32.png')} />
      <link rel="apple-touch-icon" sizes="180x180" href={asset('daal-icon-bg-180.png')} />
      <link rel="stylesheet" href={assets.css} />
      {lang === 'fa' && <link rel="stylesheet" href={assets.cssFa} />}
    </head>
  );
}

function Header({ lang, slug, assets }: { lang: Lang; slug: Slug; assets: Assets }) {
  const other = otherLang(lang);
  return (
    <header className="top">
      <div className="shell top-row">
        <a className="brand" href={href(lang, '')}>
          <img src={assets.eagle} alt="" width={32} height={32} />
          <span>
            <T fa="دال" en="Daal" />
          </span>
        </a>
        <nav className="top-links" aria-label={tr(lang, 'بخش‌ها', 'Sections')}>
          <a href={href(lang, 'iran')}>
            <T fa="در ایران هستم" en="I'm in Iran" />
          </a>
          <a href={href(lang, 'abroad')}>
            <T fa="از خارج کمک می‌کنم" en="Helping from abroad" />
          </a>
          {hasDownloads() && (
            <a href={href(lang, '', 'downloads')}>
              <T fa="دانلود" en="Download" />
            </a>
          )}
          <a className="lang-switch" href={href(other, slug)} lang={other} hrefLang={other} dir={other === 'fa' ? 'rtl' : 'ltr'}>
            {other === 'fa' ? 'فارسی' : 'English'}
          </a>
        </nav>
      </div>
    </header>
  );
}

function Footer({ lang, assets }: { lang: Lang; assets: Assets }) {
  return (
    <footer className="foot">
      <div className="shell">
        <p>
          <T fa="دال" en="Daal" /> · <bdi dir="ltr">GPL-3.0-or-later</bdi> ·{' '}
          <a href={REPO_URL} rel="noopener noreferrer">
            <T fa="کد منبع" en="Source code" />
          </a>
          {lang === 'fa' && (
            <>
              {' · '}
              <a href={assets.fontLicence}>مجوز فونت وزیرمتن (OFL)</a>
            </>
          )}
        </p>
        <p>
          <T
            fa="این صفحه ابزار آمارگیری و ردیاب ندارد. GitHub، که میزبان این صفحه است، مثل هر سایتی بازدیدها را می‌بیند."
            en="No analytics or trackers on this page. GitHub, which hosts it, sees visits like any website."
          />
        </p>
      </div>
    </footer>
  );
}

export function Page({
  lang,
  meta,
  assets,
  canonical,
  children,
}: {
  lang: Lang;
  meta: PageMeta;
  assets: Assets;
  canonical?: string;
  children: ReactNode;
}) {
  return (
    <LangProvider value={lang}>
      <html lang={lang} dir={lang === 'fa' ? 'rtl' : 'ltr'}>
        <Head lang={lang} meta={meta} assets={assets} canonical={canonical} />
        <body>
          <a className="skip" href="#main">
            <T fa="رفتن به متن" en="Skip to content" />
          </a>
          {FIXTURE && (
            <p className="preview-banner" role="note">
              {PREVIEW_BANNER[lang]}
            </p>
          )}
          <Header lang={lang} slug={meta.slug} assets={assets} />
          <main id="main" className="shell">
            <ShotUrls.Provider value={assets.shots}>{children}</ShotUrls.Provider>
          </main>
          <Footer lang={lang} assets={assets} />
        </body>
      </html>
    </LangProvider>
  );
}
