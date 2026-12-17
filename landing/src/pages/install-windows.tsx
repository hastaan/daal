import { FIXTURE } from '../catalog';
import { PlatformFiles } from '../downloads';
import { windowsReady } from '../kinds.mjs';
import { T } from '../lang';
import type { PageMeta } from '../layout';
import { A, Fold, L, Note, Path, Step, Steps, Sys, Warn } from '../ui';

export const installWindowsMeta: PageMeta = {
  slug: 'install/windows',
  title: ['نصب روی ویندوز · دال', 'Install on Windows · Daal'],
  description: ['نصب دال روی ویندوز ۱۰ و ۱۱.', 'Installing Daal on Windows 10 and 11.'],
};

/**
 * Until a connect through a relay on Windows is recorded
 * (WINDOWS_CONNECT_WALKED in kinds.mjs), this page says "Not ready yet"
 * and no guide links to it. The preview shows the guide below that line,
 * so the owner can read it.
 */
export function InstallWindows() {
  const ready = windowsReady();
  if (!ready && !FIXTURE) {
    return (
      <>
        <h1>
          <T fa="نصب روی ویندوز" en="Install on Windows" />
        </h1>
        <p className="lede">
          <T fa="هنوز آماده نیست." en="Not ready yet." />
        </p>
        <p>
          <T
            fa="دال ویندوز هنوز از راه یک رله امتحان نشده. فعلاً از اندروید یا لینوکس استفاده کنید."
            en="Daal for Windows has not been tested through a relay yet. For now, use Android or Linux."
          />
        </p>
        <p>
          <A to="">
            <T fa="صفحهٔ اول" en="Home" />
          </A>
        </p>
      </>
    );
  }
  return (
    <>
      <h1>
        <T fa="نصب روی ویندوز" en="Install on Windows" />
      </h1>
      {!ready && (
        <p className="preview-banner">
          <T
            fa="هنوز آماده نیست. این راهنما فقط در پیش‌نمایش دیده می‌شود."
            en="Not ready yet. This guide shows in the preview only."
          />
        </p>
      )}
      <p className="lede">
        <T
          fa="ویندوز ۱۰ و ۱۱، فقط ۶۴بیتی. برای ویندوز ۳۲بیتی نسخه‌ای نیست."
          en="Windows 10 and 11, 64-bit only. No 32-bit Windows."
        />
      </p>

      <Steps>
        <Step title={<T fa="فایل اصلی را بگیرید." en="Get the main file." />}>
          <PlatformFiles platform="windows" />
        </Step>
        <Step title={<T fa="اگر ویندوز هشدار داد" en="If Windows warns" />}>
          <p>
            <T
              fa={<>پنجرهٔ <Sys>Windows protected your PC</Sys>: اول <Sys>More info</Sys> و بعد <Sys>Run anyway</Sys>.</>}
              en={<>In <Sys>Windows protected your PC</Sys>: choose <Sys>More info</Sys>, then <Sys>Run anyway</Sys>.</>}
            />
          </p>
          <Note>
            <T
              fa="ویندوز هشدار می‌دهد چون دال امضای یک شرکت را ندارد."
              en="Windows warns because Daal is not signed by a company."
            />
          </Note>
          <Warn>
            <T
              fa="این کار را فقط برای فایلی بکنید که از این صفحه یا از کسی که به شما کمک می‌کند گرفته‌اید، و SHA-256 آن را بررسی کرده‌اید."
              en="Do this only for a file from this page or from your helper, after checking its SHA-256."
            />
          </Warn>
        </Step>
        <Step title={<T fa="نصب کنید." en="Install." />}>
          <p>
            <T
              fa="رمز مدیر سیستم لازم نیست. دال فقط برای کاربر شما نصب می‌شود."
              en="No admin password is needed. Daal installs for your user only."
            />
          </p>
        </Step>
        <Step title={<T fa="دال را باز کنید." en="Open Daal." />}>
          <p>
            <T
              fa="از منوی Start یا آیکون روی دسکتاپ."
              en="From the Start menu or the desktop icon."
            />
          </p>
          <p>
            <A to="iran">
              <T fa="بعد از نصب: افزودن فایل و اتصال" en="After installing: add your file and connect" />
            </A>
          </p>
        </Step>
        <Step title={<T fa="بستن پنجره دال را نمی‌بندد." en="Closing the window keeps Daal running." />}>
          <p>
            <T
              fa={<>بار اول دال می‌گوید <L k="tray_still_running" /></>}
              en={<>The first time, Daal says <L k="tray_still_running" /></>}
            />
          </p>
          <p>
            <T
              fa="در ویندوز ۱۱ آیکون ممکن است زیر فلش ^ کنار ساعت باشد."
              en="On Windows 11 the icon may be under the ^ arrow by the clock."
            />
          </p>
          <p>
            <T
              fa={<>برای بستن واقعی: <L k="tray_quit" /> در منوی همین آیکون.</>}
              en={<>To really close it: <L k="tray_quit" /> in that icon's menu.</>}
            />
          </p>
        </Step>
        <Step title={<L k="settings.autostart" />}>
          <p>
            <T
              fa={<>این گزینه در <L k="nav.settings" /> بعد از نصب روشن است. دال پنهان باز می‌شود و فقط اگر دفعهٔ قبل وصل بود، وصل می‌شود.</>}
              en={<>This switch in <L k="nav.settings" /> is on after install. Daal starts hidden, and connects only if it was connected last time.</>}
            />
          </p>
        </Step>
      </Steps>

      <h2>
        <T fa="اگر مشکلی پیش آمد" en="If something goes wrong" />
      </h2>

      <Fold title={<T fa="آنتی‌ویروس فایلی را پاک کرد، یا دال باز نمی‌شود" en="The antivirus removed a file, or Daal does not open" />}>
        <p>
          <T
            fa="ممکن است دال روی این کامپیوتر کار نکند. به کسی که به شما کمک می‌کند خبر بدهید."
            en="Daal may not work on this computer. Tell your helper."
          />
        </p>
      </Fold>

      <Fold title={<T fa="ویندوز نصب را کاملاً مسدود کرد (Smart App Control)" en="Windows blocked it completely (Smart App Control)" />}>
        <p>
          <T
            fa="روی بعضی ویندوزهای ۱۱ تازه، Smart App Control برنامه‌های بدون امضا را مسدود می‌کند و راهی برای رد شدن ندارد. دال روی این کامپیوتر اجرا نمی‌شود."
            en="On some new Windows 11 installs, Smart App Control blocks unsigned apps with no way past it. Daal cannot run on that computer."
          />
        </p>
      </Fold>

      <Fold title={<T fa="نصب‌کنندهٔ کم‌حجم با خطا متوقف شد" en="The small installer stopped with an error" />}>
        <p>
          <T
            fa="فایل اصلی (نسخهٔ کامل) را بگیرید؛ بدون اینترنت نصب می‌شود."
            en="Use the main (full) installer; it installs without internet."
          />
        </p>
      </Fold>

      <Fold title={<T fa="بعد از بسته شدن ناگهانی دال، اینترنت قطع شد" en="The internet stopped after Daal was closed by force" />}>
        <p>
          <T fa="دال را یک بار باز کنید." en="Open Daal once." />
        </p>
      </Fold>

      <Fold title={<T fa="یک برنامه از دال رد نمی‌شود" en="One app does not go through Daal" />}>
        <p>
          <L k="conn.proxy.on" line />
        </p>
        <p>
          <T
            fa="برای برنامه‌های دیگر، مثل Telegram Desktop، آدرس پروکسی را در تنظیمات خود برنامه بگذارید (نوع HTTP): "
            en="For other apps, such as Telegram Desktop, put the proxy address in the app's own settings (type HTTP): "
          />
          <Path>
            <L k="ui.details" />
            <L k="conn.proxy.address" />
            <L k="conn.proxy.copy" />
          </Path>
        </p>
      </Fold>

      <Fold title={<T fa="نسخهٔ تازه" en="Updates" />}>
        <p>
          <T
            fa="نسخهٔ تازه را روی همین نصب کنید. فایل‌ها و آدرستان سر جایش می‌ماند."
            en="Install the new version over the old one. Your files and address stay."
          />
        </p>
      </Fold>

      <p>
        <A to="verify">
          <T fa="بررسی فایل دانلودشده" en="Check a download" />
        </A>
      </p>
    </>
  );
}
