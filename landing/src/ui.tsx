// Small building blocks shared by the pages. No inline styles: the page's
// Content-Security-Policy allows only its own stylesheets.

import { Children, type ReactNode } from 'react';
import { label } from './labels';
import { T, useLang, type Lang } from './lang';
import { href, type Slug } from './site';
import { WINDOWS_SHOWN } from './catalog';

/**
 * An app label, quoted: «افزودن فایل» / “Add my file”. `line` for a whole
 * sentence the app shows (no quote marks: it may hold its own).
 */
export function L({ k, vars, line }: { k: string; vars?: Record<string, string>; line?: boolean }) {
  const lang = useLang();
  const text = label(k, lang, vars);
  if (line) return <span className="ui-line">{text}</span>;
  return <span className="ui">{lang === 'fa' ? `«${text}»` : `“${text}”`}</span>;
}

/** A label from the system (Android, Windows), not from Daal: English as the system shows it. */
export function Sys({ children }: { children: ReactNode }) {
  return (
    <span className="ui" dir="ltr">
      {children}
    </span>
  );
}

/** A menu path: a ← b ← c in Persian, a → b → c in English. */
export function Path({ children }: { children: ReactNode }) {
  const lang = useLang();
  const items = Children.toArray(children);
  const sep = lang === 'fa' ? ' ← ' : ' → ';
  return (
    <span className="path">
      {items.map((c, i) => (
        <span key={i}>
          {i > 0 && sep}
          {c}
        </span>
      ))}
    </span>
  );
}

/** Left-to-right text inside a line: file names, versions, addresses. */
export function Ltr({ children }: { children: ReactNode }) {
  return <bdi dir="ltr">{children}</bdi>;
}

/** Inline code, always left to right. */
export function C({ children }: { children: ReactNode }) {
  return (
    <code dir="ltr" translate="no">
      {children}
    </code>
  );
}

/** A command block, always left to right. */
export function Cmd({ children }: { children: string }) {
  return (
    <pre dir="ltr" translate="no">
      <code>{children}</code>
    </pre>
  );
}

export function Steps({ children }: { children: ReactNode }) {
  return <ol className="steps">{children}</ol>;
}

/** A step: a bold first line, then optional notes. */
export function Step({ title, children }: { title: ReactNode; children?: ReactNode }) {
  return (
    <li>
      <p className="step-title">{title}</p>
      {children}
    </li>
  );
}

/** A problem or an extra, closed by default. */
export function Fold({ title, children, id }: { title: ReactNode; children: ReactNode; id?: string }) {
  return (
    <details id={id}>
      <summary>{title}</summary>
      <div className="fold-body">{children}</div>
    </details>
  );
}

export function Note({ children }: { children: ReactNode }) {
  return <p className="note">{children}</p>;
}

/** A short warning line. */
export function Warn({ children }: { children: ReactNode }) {
  return <p className="warn">{children}</p>;
}

export function A({ to, hash, children }: { to: Slug; hash?: string; children: ReactNode }) {
  const lang = useLang();
  return <a href={href(lang, to, hash)}>{children}</a>;
}

/** Which chat to use. Said once on the Iran and abroad pages. */
export function ChatAdvice() {
  return (
    <div className="box" id="chat">
      <p className="box-title">
        <T fa="کدام پیام‌رسان؟" en="Which chat?" />
      </p>
      <p>
        <T
          fa="بهتر از همه، پیام‌رسانی که رمزگذاری سرتاسری دارد، مثل سیگنال یا واتس‌اپ. گفت‌وگوی معمولی تلگرام این‌طور نیست. اگر هیچ‌کدام کار نکرد، از ایمیل استفاده کنید. از پیامک و پیام‌رسان‌های ایرانی استفاده نکنید."
          en="Best: a chat with end-to-end encryption, such as Signal or WhatsApp. An ordinary Telegram chat is not one. If none of these works, use email. Never SMS or an Iranian messenger."
        />
      </p>
      <p>
        <T
          fa="در تماس تلفنی معمولی و پیامک اسمی از دال نبرید."
          en="Do not name Daal on a plain phone call or by SMS."
        />
      </p>
    </div>
  );
}

/** Daal is in no store. Said once wherever files are offered. */
export function FakesLine() {
  return (
    <Warn>
      <T
        fa="دال در هیچ فروشگاه برنامه‌ای نیست. دالی که از فروشگاه، کانال یا سایت دیگری بیاید، این دال نیست."
        en="Daal is in no app store. A Daal from a store, a channel or another site is not this one."
      />
    </Warn>
  );
}

/** Links to the install guides and the check page. */
export function InstallLinks() {
  return (
    <nav className="more" aria-label={useLang() === 'fa' ? 'راهنمای نصب' : 'Install guides'}>
      <p className="more-title">
        <T fa="راهنمای نصب" en="Install guides" />
      </p>
      <ul>
        <li>
          <A to="install/android">
            <T fa="اندروید" en="Android" />
          </A>
        </li>
        {WINDOWS_SHOWN && (
          <li>
            <A to="install/windows">
              <T fa="ویندوز" en="Windows" />
            </A>
          </li>
        )}
        <li>
          <A to="install/linux">
            <T fa="لینوکس" en="Linux" />
          </A>
        </li>
        <li>
          <A to="verify">
            <T fa="بررسی فایل دانلودشده" en="Check a download" />
          </A>
        </li>
      </ul>
    </nav>
  );
}

/** The other language's name, for the switch link. */
export function otherLang(lang: Lang): Lang {
  return lang === 'fa' ? 'en' : 'fa';
}
