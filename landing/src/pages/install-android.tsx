import { PlatformFiles } from '../downloads';
import { T } from '../lang';
import type { PageMeta } from '../layout';
import { A, Fold, L, Note, Step, Steps, Sys } from '../ui';

export const installAndroidMeta: PageMeta = {
  slug: 'install/android',
  title: ['نصب روی اندروید · دال', 'Install on Android · Daal'],
  description: ['نصب دال روی گوشی اندروید، قدم به قدم.', 'Installing Daal on an Android phone, step by step.'],
};

export function InstallAndroid() {
  return (
    <>
      <h1>
        <T fa="نصب روی اندروید" en="Install on Android" />
      </h1>
      <p className="lede">
        <T fa="اندروید ۷ یا جدیدتر." en="Android 7 or newer." />
      </p>

      <Steps>
        <Step title={<T fa="فایل را بگیرید." en="Get the file." />}>
          <PlatformFiles platform="android" />
          <Note>
            <T
              fa="دو فایل هست: یکی برای بیشتر گوشی‌ها (arm64) و یکی برای گوشی‌های قدیمی‌تر (arm32). دومی را فقط وقتی بگیرید که اولی نصب نشد."
              en="There are two files: one for most phones (arm64), one for older phones (arm32). Use the second only if the first does not install."
            />
          </Note>
        </Step>
        <Step title={<T fa="فایل را باز کنید." en="Open the file." />}>
          <p>
            <T
              fa="اندروید می‌پرسد برنامه‌ای که فایل را با آن باز کردید (مرورگر یا پیام‌رسان) اجازهٔ نصب برنامه دارد یا نه. اجازه بدهید و برگردید."
              en="Android asks whether the app you opened it from (browser or chat) may install apps. Allow it and go back."
            />
          </p>
        </Step>
        <Step title={<T fa="اگر Play Protect هشدار داد" en="If Play Protect warns" />}>
          <p>
            <T
              fa={<><Sys>More details</Sys> (جزئیات بیشتر) و بعد <Sys>Install anyway</Sys> (در هر صورت نصب شود) را انتخاب کنید.</>}
              en={<>Choose <Sys>More details</Sys>, then <Sys>Install anyway</Sys>.</>}
            />
          </p>
          <p>
            <T
              fa="اگر پرسید برنامه برای بررسی به Google فرستاده شود، قبول نکنید."
              en="If it offers to send the app to Google for a scan, say no."
            />
          </p>
          <Note>
            <T
              fa="Play Protect هشدار می‌دهد چون دال در Google Play نیست. نوشته‌های این پنجره در گوشی‌های مختلف کمی فرق دارد."
              en="It warns because Daal is not on Google Play. The words differ a little between phones."
            />
          </Note>
        </Step>
        <Step title={<T fa="دال را باز کنید." en="Open Daal." />}>
          <p>
            <A to="iran">
              <T fa="در ایران هستم: بعد از نصب" en="I'm in Iran: after installing" />
            </A>
            {' · '}
            <A to="abroad">
              <T fa="از خارج کمک می‌کنم" en="Helping from abroad" />
            </A>
          </p>
        </Step>
      </Steps>

      <h2>
        <T fa="بیشتر" en="More" />
      </h2>

      <Fold
        title={
          <T
            fa="دال می‌نویسد Chrome یا Android System WebView را به‌روز کنید"
            en="Daal says to update Chrome or Android System WebView"
          />
        }
      >
        <p>
          <T
            fa="گوشی‌های قدیمی گاهی مرورگر داخلی کهنه‌ای دارند. هر دو را از Google Play به‌روز کنید."
            en="Old phones sometimes have an old built-in browser. Update both from Google Play."
          />
        </p>
        <p>
          <T
            fa="Google Play از داخل ایران اغلب به‌روزرسانی نمی‌دهد. این کار را پیش از آنکه به دال نیاز داشته باشید بکنید، یا از کسی که به شما کمک می‌کند کمک بگیرید. این‌ها را از سایت‌های دیگر دانلود نکنید."
            en="From inside Iran, Google Play often refuses updates. Do it before you need Daal, or ask your helper. Do not get them from other sites."
          />
        </p>
      </Fold>

      <Fold title={<T fa="نسخهٔ تازه" en="Updates" />}>
        <p>
          <T
            fa="نسخهٔ تازه را روی همین برنامه نصب کنید. قبلش دال را حذف نکنید: حذف، آدرستان را عوض می‌کند و فایل تازه لازم می‌شود."
            en="Install the new version over the old one. Never uninstall first: that makes a new address and you need a new file."
          />
        </p>
        <p>
          <T
            fa="اگر اندروید نسخهٔ تازه را نصب نکرد، دست نگه دارید: آن فایل از همان سازنده نیست."
            en="If Android refuses the update, stop: that file is not from the same source."
          />
        </p>
      </Fold>

      <Fold title={<T fa="شمارهٔ نسخه" en="Which version do I have?" />}>
        <p>
          <T
            fa={<>پایین صفحهٔ <L k="nav.settings" /> در دال، مثلاً <L k="settings.version" vars={{ version: '0.3.0 (…)' }} />.</>}
            en={<>At the bottom of <L k="nav.settings" /> in Daal, for example <L k="settings.version" vars={{ version: '0.3.0 (…)' }} />.</>}
          />
        </p>
      </Fold>

      <Fold title={<T fa="اجازهٔ نصب را دوباره ببندید" en="Turn the install permission off again" />}>
        <p>
          <T
            fa="بعد از نصب می‌توانید اجازهٔ نصب برنامه را برای آن مرورگر یا پیام‌رسان در تنظیمات گوشی دوباره خاموش کنید."
            en="After installing, you can turn off “install unknown apps” for that browser or chat again, in the phone's settings."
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
