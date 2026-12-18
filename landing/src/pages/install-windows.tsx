import type { ReactNode } from 'react';
import { FIXTURE } from '../catalog';
import { PlatformFiles } from '../downloads';
import { windowsReady } from '../kinds.mjs';
import { T } from '../lang';
import type { PageMeta } from '../layout';
import { Shot, ShotLang } from '../shots';
import { A, Fold, L, Note, Path, Step, Steps, Sys, Warn } from '../ui';

/** A button of Daal's Persian installer, quoted as it shows. */
function B({ children }: { children: ReactNode }) {
  return <span className="ui">{children}</span>;
}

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
        <p className="preview-banner in-page">
          <T
            fa="هنوز آماده نیست. این راهنما فقط در پیش‌نمایش دیده می‌شود."
            en="Not ready yet. This guide shows in the preview only."
          />
        </p>
      )}
      <p className="lede">
        <T
          fa="ویندوز ۱۰ و ۱۱، فقط ۶۴ بیتی. برای ویندوز ۳۲ بیتی نسخه‌ای نیست."
          en="Windows 10 and 11, 64-bit only. No 32-bit Windows."
        />
      </p>

      <Steps>
        <Step title={<T fa="فایل اصلی را بگیرید." en="Get the main file." />}>
          <PlatformFiles platform="windows" />
        </Step>
        <Step title={<T fa="فایل را باز کنید. ویندوز هشدار می‌دهد." en="Open the file. Windows warns." />}>
          <ul className="pages">
            <li>
              <T
                fa={<>با اینترنت: <Sys>Windows protected your PC</Sys>. اول <Sys>More info</Sys>، بعد <Sys>Run anyway</Sys>.</>}
                en={<>With internet: <Sys>Windows protected your PC</Sys>. Choose <Sys>More info</Sys>, then <Sys>Run anyway</Sys>.</>}
              />
            </li>
          </ul>
          <Shot id="win-smartscreen-online-1" />
          <Shot id="win-smartscreen-online-2" />
          <ul className="pages">
            <li>
              <T
                fa={<>بدون اینترنت: <Sys>SmartScreen can't be reached right now</Sys>. <Sys>Run</Sys> را انتخاب کنید.</>}
                en={<>Without internet: <Sys>SmartScreen can't be reached right now</Sys>. Choose <Sys>Run</Sys>.</>}
              />
            </li>
          </ul>
          <Shot id="win-smartscreen-offline" />
          <Note>
            <T
              fa={<>ویندوز هشدار می‌دهد و می‌نویسد <Sys>Unknown Publisher</Sys>، چون دال امضای یک شرکت را ندارد.</>}
              en={<>Windows warns, and says <Sys>Unknown Publisher</Sys>, because Daal is not signed by a company.</>}
            />
          </Note>
          <Warn>
            <T
              fa="این کار را فقط وقتی بکنید که SHA-256 فایل را بررسی کرده‌اید."
              en="Do this only after checking the file's SHA-256."
            />
          </Warn>
        </Step>
        <Step title={<T fa="نصب کنید." en="Install." />}>
          <ul className="pages">
            <li>
              <T fa={<>«نصب دال»: <B>«ادامه»</B></>} en={<>“Install Daal”: <Sys>Next</Sys></>} />
            </li>
            <li>
              <T fa={<>«محل نصب»: <B>«ادامه»</B></>} en={<>“Install location”: <Sys>Next</Sys></>} />
            </li>
            <li>
              <T fa={<>«نصب شد»: <B>«ادامه»</B></>} en={<>“Installed”: <Sys>Next</Sys></>} />
            </li>
            <li>
              <T fa={<>«دال نصب شد»: <B>«تمام»</B></>} en={<>“Daal is installed”: <Sys>Finish</Sys></>} />
            </li>
          </ul>
          <ShotLang fa="win-finish-fa" en="win-finish-en" />
          <Note>
            <T
              fa={<>روی ویندوز انگلیسی همین صفحه‌ها انگلیسی‌اند: سه بار <Sys>Next</Sys>، بعد <Sys>Finish</Sys>.</>}
              en="On a Persian Windows these pages are in Persian."
            />
          </Note>
          <p>
            <T
              fa="رمز مدیر سیستم لازم نیست. دال فقط برای حساب کاربری شما نصب می‌شود."
              en="No admin password is needed. Daal installs for your user only."
            />
          </p>
        </Step>
        <Step title={<T fa="دال باز می‌شود." en="Daal opens." />}>
          <p>
            <T
              fa="دفعه‌های بعد: از منوی Start یا آیکون روی دسکتاپ."
              en="Later: from the Start menu or the desktop icon."
            />
          </p>
          <p>
            <A to="iran">
              <T fa="بعد از نصب: افزودن فایل و اتصال" en="After installing: add your file and connect" />
            </A>
          </p>
        </Step>
        <Step title={<T fa="با بستن پنجره، دال بسته نمی‌شود." en="Closing the window keeps Daal running." />}>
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
          <ShotLang fa="win-tray-fa" en="win-tray-en" />
          <p>
            <T
              fa={<>با کلیک روی آیکون، پنجرهٔ دال باز می‌شود. برای بستن کامل: کلیک راست روی آیکون، بعد <L k="tray_quit" />.</>}
              en={<>Click the icon to open Daal. To quit fully: right-click it, then <L k="tray_quit" />.</>}
            />
          </p>
        </Step>
        <Step title={<L k="settings.autostart" />}>
          <p>
            <T
              fa={<>این گزینه در <L k="nav.settings" /> بعد از نصب روشن است. دال بدون پنجره باز می‌شود و فقط اگر دفعهٔ قبل وصل بود، وصل می‌شود.</>}
              en={<>This switch in <L k="nav.settings" /> is on after install. Daal starts without a window, and connects only if it was connected last time.</>}
            />
          </p>
        </Step>
      </Steps>

      <h2>
        <T fa="حذف دال" en="Uninstall" />
      </h2>
      <ul className="pages">
        <li>
          <T
            fa={<>در تنظیمات ویندوز: <Path><Sys>Settings</Sys><Sys>Apps</Sys><Sys>Installed apps</Sys></Path>. کنار Daal، <Sys>…</Sys> و بعد <Sys>Uninstall</Sys>.</>}
            en={<>In Windows <Path><Sys>Settings</Sys><Sys>Apps</Sys><Sys>Installed apps</Sys></Path>: <Sys>…</Sys> next to Daal, then <Sys>Uninstall</Sys>.</>}
          />
        </li>
        <li>
          <T fa={<>«حذف دال»: <B>«حذف»</B></>} en={<>“Uninstall Daal”: <Sys>Uninstall</Sys></>} />
        </li>
        <li>
          <T fa={<>«حذف شد»: <B>«بستن»</B></>} en={<>“Uninstalled”: <Sys>Close</Sys></>} />
        </li>
      </ul>
      <ShotLang fa="win-uninstall-fa" en="win-uninstall-en" />
      <Note>
        <T
          fa={<>ویندوز ۱۰: <Path><Sys>Settings</Sys><Sys>Apps</Sys><Sys>Apps &amp; features</Sys></Path>.</>}
          en={<>Windows 10: <Path><Sys>Settings</Sys><Sys>Apps</Sys><Sys>Apps &amp; features</Sys></Path>.</>}
        />
      </Note>
      <p>
        <T
          fa={<>راه‌ها و کلیدهایتان روی کامپیوتر می‌مانند. برای پاک کردن آن‌ها، قبل از حذف، <L k="settings.erase.row_desktop" /> را در <L k="nav.settings" /> دال انتخاب کنید.</>}
          en={<>Your routes and keys stay on the computer. To remove them, first use <L k="settings.erase.row_desktop" /> in Daal's <L k="nav.settings" />.</>}
        />
      </p>

      <h2>
        <T fa="اگر مشکلی پیش آمد" en="If something goes wrong" />
      </h2>

      <Fold title={<T fa="آنتی‌ویروس فایلی را پاک کرد، یا دال باز نمی‌شود" en="The antivirus removed a file, or Daal does not open" />}>
        <p>
          <T
            fa="ممکن است دال روی این کامپیوتر کار نکند. به کسی که دال را برایتان فرستاده خبر بدهید."
            en="Daal may not work on this computer. Tell your helper."
          />
        </p>
      </Fold>

      <Fold title={<T fa={<>ویندوز نصب را کاملاً مسدود کرد <bdi dir="ltr">(Smart App Control)</bdi></>} en="Windows blocked it completely (Smart App Control)" />}>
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

      <Fold title={<T fa="یک برنامه با دال وصل نمی‌شود" en="One app does not go through Daal" />}>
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
            fa="فایل نصب نسخهٔ تازه را باز کنید. در صفحهٔ «دال از قبل نصب است» گزینهٔ اول را نگه دارید و «ادامه» را انتخاب کنید. فایل‌ها و آدرستان سر جایشان می‌مانند."
            en={<>Open the new installer. On “Already installed”, keep the first choice and choose <Sys>Next</Sys>. Your files and address stay.</>}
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
