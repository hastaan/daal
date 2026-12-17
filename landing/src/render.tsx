// Build-time entry (build.mjs runs it in Node after an SSR build). Turns
// every page into finished HTML. Nothing here runs in a browser.

import type { ComponentType } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { FIXTURE } from './catalog';
import { LANGS } from './lang';
import { Page, type Assets, type PageMeta } from './layout';
import { PREVIEW_BANNER } from './text-rules.mjs';
import { SHOTS } from './shots';
import { Abroad, abroadMeta } from './pages/abroad';
import { Home, homeMeta } from './pages/home';
import { InstallAndroid, installAndroidMeta } from './pages/install-android';
import { InstallLinux, installLinuxMeta } from './pages/install-linux';
import { InstallWindows, installWindowsMeta } from './pages/install-windows';
import { Iran, iranMeta } from './pages/iran';
import { LinuxCli, linuxCliMeta } from './pages/linux-cli';
import { Verify, verifyMeta } from './pages/verify';
import { BASE, href } from './site';

export { BASE, FIXTURE, PREVIEW_BANNER, SHOTS };
export type { Assets };

const PAGES: [PageMeta, ComponentType][] = [
  [homeMeta, Home],
  [iranMeta, Iran],
  [abroadMeta, Abroad],
  [installAndroidMeta, InstallAndroid],
  [installWindowsMeta, InstallWindows],
  [installLinuxMeta, InstallLinux],
  [verifyMeta, Verify],
  [linuxCliMeta, LinuxCli],
];

export interface OutFile {
  /** Path inside dist/, e.g. "fa/iran/index.html". */
  path: string;
  html: string;
}

function doc(markup: string): string {
  return `<!DOCTYPE html>\n${markup}\n`;
}

/** The page GitHub Pages serves at any missing address: absolute links only, both languages. */
function notFound(assets: Assets): string {
  return doc(
    renderToStaticMarkup(
      <html lang="en" dir="ltr">
        <head>
          <meta charSet="utf-8" />
          <meta name="viewport" content="width=device-width, initial-scale=1" />
          <meta
            httpEquiv="Content-Security-Policy"
            content="default-src 'none'; style-src 'self'; img-src 'self'; font-src 'self'; base-uri 'none'; form-action 'none'"
          />
          <meta name="referrer" content="no-referrer" />
          <meta name="robots" content="noindex" />
          <title>Daal · 404</title>
          <link rel="stylesheet" href={assets.css} />
          {/* The Persian line needs the Persian font; its unicode-range
              keeps it from loading for the English line. */}
          <link rel="stylesheet" href={assets.cssFa} />
        </head>
        <body>
          <main id="main" className="shell notfound">
            <h1>404</h1>
            <p lang="fa" dir="rtl">
              این صفحه پیدا نشد. <a href={href('fa', '')}>صفحهٔ اول دال</a>
            </p>
            <p>
              This page was not found. <a href={href('en', '')}>Daal home</a>
            </p>
          </main>
        </body>
      </html>,
    ),
  );
}

export function renderSite(assets: Assets): OutFile[] {
  const out: OutFile[] = [];
  for (const lang of LANGS) {
    for (const [meta, Body] of PAGES) {
      const html = doc(
        renderToStaticMarkup(
          <Page lang={lang} meta={meta} assets={assets}>
            <Body />
          </Page>,
        ),
      );
      out.push({ path: `${lang}/${meta.slug ? `${meta.slug}/` : ''}index.html`, html });
    }
  }
  // /daal/ is the Persian home, with no redirect: the first screen in the
  // language of the people who need it most, one round trip on a slow link.
  out.push({
    path: 'index.html',
    html: doc(
      renderToStaticMarkup(
        <Page lang="fa" meta={homeMeta} assets={assets} canonical={href('fa', '')}>
          <Home />
        </Page>,
      ),
    ),
  });
  out.push({ path: '404.html', html: notFound(assets) });
  return out;
}
