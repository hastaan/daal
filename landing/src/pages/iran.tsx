import { filesFor } from '../catalog';
import { T } from '../lang';
import type { PageMeta } from '../layout';
import { A, C, ChatAdvice, FakesLine, Fold, InstallLinks, L, Note, Path, Step, Steps } from '../ui';

export const iranMeta: PageMeta = {
  slug: 'iran',
  title: ['در ایران هستم · دال', "I'm in Iran · Daal"],
  description: ['دال را نصب کنید، فایلتان را اضافه کنید و وصل شوید.', 'Install Daal, add your file and connect.'],
};

export function Iran() {
  const desktopFiles = filesFor('windows').length + filesFor('linux').length > 0;
  return (
    <>
      <h1>
        <T fa="در ایران هستم" en="I'm in Iran" />
      </h1>
      <p className="lede">
        <T fa="دال را نصب کنید، فایلتان را اضافه کنید و وصل شوید." en="Install Daal, add your file and connect." />
      </p>

      <Steps>
        <Step title={<T fa="دال را بگیرید." en="Get Daal." />}>
          <p>
            <T
              fa="فایل برنامه را از کسی بگیرید که به شما کمک می‌کند، در یک پیام‌رسان با رمزگذاری سرتاسری."
              en="Get the app file from the person helping you, in an end-to-end encrypted chat."
            />
          </p>
          {desktopFiles && (
            <Note>
              <T fa="روی کامپیوتر می‌توانید " en="On a computer you can also " />
              <A to="" hash="downloads">
                <T fa="از همین سایت دانلود کنید" en="download it from this site" />
              </A>
              <T fa="؛ بعد " en="; then " />
              <A to="verify">
                <T fa="SHA-256 آن را بررسی کنید" en="check its SHA-256" />
              </A>
              <T fa="." en="." />
            </Note>
          )}
        </Step>
        <Step
          title={
            <T
              fa={<>دال را باز کنید و زبان را انتخاب کنید. بعد <L k="onboarding.branch.recipient" /> را انتخاب کنید.</>}
              en={<>Open Daal, choose your language, then <L k="onboarding.branch.recipient" />.</>}
            />
          }
        />
        <Step title={<T fa="آدرستان را بفرستید." en="Send your address." />}>
          <p>
            <Path>
              <L k="auto.no_file_link" />
              <L k="recipient.address.send" />
            </Path>
            <T fa={<> (روی کامپیوتر: <L k="recipient.address.copy" />)</>} en={<> (on a computer: <L k="recipient.address.copy" />)</>} />
          </p>
          <p>
            <T
              fa="آدرس را در همان گفت‌وگو برای او بفرستید. او با همین آدرس، فایلتان را می‌سازد."
              en="Send it to your helper in the same chat. They make your file with it."
            />
          </p>
          <Note>
            <L k="recipient.address.footer" line />
          </Note>
        </Step>
        <Step title={<T fa="فایلی را که برایتان می‌فرستد، اضافه کنید." en="Add the file they send back." />}>
          <p>
            <Path>
              <L k="auto.add_file" />
              <L k="add.choose.file" />
            </Path>
          </p>
          <p>
            <T
              fa="یا فایل را از داخل گفت‌وگو باز کنید و دال را انتخاب کنید."
              en="Or open the file from the chat and choose Daal."
            />
          </p>
        </Step>
        <Step title={<T fa="کلمه‌ها را بررسی کنید." en="Check the words." />}>
          <p>
            <T
              fa={<>دال می‌پرسد <L k="trust.title" vars={{ name: '…' }} /> و چند کلمه نشان می‌دهد.</>}
              en={<>Daal asks <L k="trust.title" vars={{ name: '…' }} /> and shows a few words.</>}
            />
          </p>
          <p>
            <T
              fa="این کلمه‌ها را در همان پیام‌رسان، با پیام یا تماس صوتی، با کلمه‌هایی که او می‌بیند مقایسه کنید؛ نه با تلفن معمولی."
              en="Compare them with the words your helper sees in the same chat app, by message or by a call in that app. Never a plain phone call."
            />
          </p>
          <p>
            <T
              fa={<>اگر یکی بود: <L k="trust.trust" />. اگر نبود: <L k="trust.cancel" />، و به او خبر بدهید.</>}
              en={<>They match: <L k="trust.trust" />. They don't: <L k="trust.cancel" />, and tell your helper.</>}
            />
          </p>
        </Step>
        <Step title={<T fa={<>با <L k="conn.headline_disconnected" /> وصل شوید.</>} en={<>Choose <L k="conn.headline_disconnected" />.</>} />}>
          <p>
            <T
              fa={<>بار اول اندروید برای VPN اجازه می‌خواهد؛ قبول کنید. بعد دال می‌نویسد <L k="conn.headline_connected" />.</>}
              en={<>The first time, Android asks to allow a VPN: allow it. Then Daal shows <L k="conn.headline_connected" />.</>}
            />
          </p>
          <Note>
            <T fa="روی کامپیوتر: " en="On a computer: " />
            <L k="conn.proxy.on" line />
          </Note>
        </Step>
      </Steps>

      <ChatAdvice />
      <FakesLine />

      <h2>
        <T fa="اگر مشکلی پیش آمد" en="If something goes wrong" />
      </h2>

      <Fold title={<L k="vpn.consent.other_vpn" line />}>
        <p>
          <T
            fa={<>در دال <L k="vpn.consent.settings" /> را انتخاب کنید. کنار آن برنامه، چرخ‌دنده را انتخاب کنید و «VPN همیشه روشن» <bdi dir="ltr">(Always-on VPN)</bdi> را خاموش کنید.</>}
            en={<>In Daal choose <L k="vpn.consent.settings" />. Choose the gear next to that app and turn off Always-on VPN.</>}
          />
        </p>
        <p>
          <T fa="بستن آن برنامه کافی نیست." en="Closing the other app is not enough." />
        </p>
      </Fold>

      <Fold title={<L k="vpn.consent.denied" line />}>
        <p>
          <T
            fa={<><L k="auto.try_again" /> را انتخاب کنید و وقتی اندروید اجازه خواست، قبول کنید.</>}
            en={<>Choose <L k="auto.try_again" /> and allow Android's request.</>}
          />
        </p>
      </Fold>

      <Fold title={<L k="add.err.ErrExpiredBundle" line />}>
        <p>
          <T fa="از کسی که دال را برایتان فرستاده، فایل تازه بخواهید." en="Ask your helper for a new file." />
        </p>
      </Fold>

      <Fold title={<L k="add.err.reason.publisher_revoked" line />}>
        <p>
          <T fa="از فرستنده بپرسید چرا، و فایل تازه بخواهید." en="Ask your helper why, and for a new file." />
        </p>
      </Fold>

      <Fold title={<L k="conn.headline_no_internet" line />}>
        <p>
          <L k="conn.no_internet.line" line />
        </p>
      </Fold>

      <Fold title={<T fa="هیچ راهی وصل نمی‌شود" en="Nothing connects" />} id="nothing-connects">
        <p>
          <T
            fa="زیر پیام، دال قدم بعدی را می‌گوید. اول همان را انجام دهید."
            en="Under the message, Daal says the next step. Do that first."
          />
        </p>
        <p>
          <T fa="اگر باز وصل نشد، به این ترتیب:" en="If it still does not connect, in this order:" />
        </p>
        <ol>
          <li>
            <T fa="شبکهٔ دیگری را امتحان کنید: اینترنت همراه یا Wi-Fi." en="Try the other network: mobile data or Wi-Fi." />
          </li>
          <li>
            <L k="common.retry" />
          </li>
          <li>
            <Path>
              <L k="nav.network" />
              <span>⋯</span>
              <L k="files.refresh.action" />
            </Path>
          </li>
          <li>
            <T fa="فقط اگر کدی برایتان فرستاده‌اند: " en="Only if your helper sent you a code: " />
            <Path>
              <span>⋯</span>
              <L k="conn.more.add" />
              <L k="add.choose.code" />
              <L k="add.code.go" />
            </Path>
          </li>
          <li>
            <T fa="فایل تازه بخواهید." en="Ask for a new file." />
          </li>
        </ol>
        <Note>
          <T
            fa="یک دور کامل تلاش ممکن است حدود یک دقیقه و نیم طول بکشد. اگر ارتباط با خارج کاملاً قطع باشد، از دال هم کاری برنمی‌آید."
            en="A full round of tries can take about a minute and a half. If the international internet is cut completely, Daal cannot work."
          />
        </Note>
      </Fold>

      <Fold title={<T fa="دال در پس‌زمینه قطع می‌شود" en="Daal stops in the background" />}>
        <p>
          <T
            fa={<>دال یک بار می‌پرسد <L k="home.always_on.battery" />. <L k="home.battery.allow" /> را انتخاب کنید و در پنجرهٔ اندروید هم اجازه بدهید.</>}
            en={<>Daal asks once: <L k="home.always_on.battery" />. Choose <L k="home.battery.allow" />, and allow it in Android's window too.</>}
          />
        </p>
      </Fold>

      <Fold title={<T fa="روی کامپیوتر، یک برنامه وصل نمی‌شود" en="On a computer, one app does not connect" />}>
        <p>
          <T
            fa="بعضی برنامه‌ها، مثل Telegram Desktop، از پروکسی سیستم استفاده نمی‌کنند. آدرس دال را در تنظیمات پروکسی خود آن برنامه بگذارید:"
            en="Some apps, such as Telegram Desktop, ignore the system proxy. Put Daal's address in that app's own proxy setting:"
          />
        </p>
        <p>
          <Path>
            <L k="ui.details" />
            <L k="conn.proxy.address" />
            <L k="conn.proxy.copy" />
          </Path>
        </p>
        <p>
          <T
            fa="نوع پروکسی را HTTP بگذارید، نه SOCKS."
            en="Set it as an HTTP proxy, not SOCKS."
          />
        </p>
        <p>
          <T
            fa={<>روی KDE، XFCE یا LXQt دال می‌نویسد <L k="conn.proxy.not_set" vars={{ address: '…' }} />. همین آدرس را در تنظیمات پروکسی سیستم یا مرورگر بگذارید.</>}
            en={<>On KDE, XFCE or LXQt Daal shows <L k="conn.proxy.not_set" vars={{ address: '…' }} />. Put that address in the system or browser proxy settings.</>}
          />
        </p>
        <Note>
          <T fa="بازی‌ها و تماس‌های صوتی معمولاً از راه دال نمی‌روند." en="Games and voice calls usually do not go through Daal." />
        </Note>
      </Fold>

      <Fold title={<T fa="یک سایت ایرانی باز نمی‌شود" en="An Iranian site does not open" />}>
        <p>
          <T
            fa="بانک‌ها، درگاه‌های پرداخت و سایت‌های دولتی معمولاً با آی‌پی خارج باز نمی‌شوند."
            en="Banks, payment pages and government sites often do not open from a foreign IP."
          />
        </p>
        <p>
          <T
            fa={<>روی کامپیوتر، سایت‌های <C>.ir</C> خودشان مستقیم باز می‌شوند. روی گوشی همه‌چیز از راه دال می‌رود: برای این سایت‌ها <L k="auto.holding.disconnect" /> را انتخاب کنید و بعد دوباره وصل شوید.</>}
            en={<>On a computer, <C>.ir</C> sites already go direct. On a phone everything goes through Daal: choose <L k="auto.holding.disconnect" /> for those sites, then connect again.</>}
          />
        </p>
        <p>
          <T
            fa="ورود به سایت ایرانی از راه این سرور ممکن است آدرس سرور را لو بدهد."
            en="Logging into an Iranian site through your helper's server can also give that server away."
          />
        </p>
      </Fold>

      <Fold title={<T fa="نسخهٔ تازهٔ برنامه، روی گوشی" en="A new version, on a phone" />}>
        <p>
          <T
            fa="نسخهٔ تازه را روی همین برنامه نصب کنید. قبلش دال را حذف نکنید: حذف، آدرستان را عوض می‌کند و فایل تازه لازم می‌شود."
            en="Install the new version over the old one. Do not uninstall first: that makes a new address and you need a new file."
          />
        </p>
      </Fold>

      <Fold title={<T fa="اگر ممکن است گوشی‌تان را بگردند" en="If your phone may be checked" />}>
        <p>
          <T
            fa="بعد از نصب، فایل نصب را از «دانلودها» و از گفت‌وگو پاک کنید. فایل دال را هم بعد از افزودن، از همین دو جا پاک کنید."
            en="After installing, delete the install file from Downloads and from the chat. After adding your Daal file, delete it from both places too."
          />
        </p>
        <p>
          <T fa="این صفحه را هم از تاریخچهٔ مرورگر پاک کنید." en="Clear this page from the browser history too." />
        </p>
        <p>
          <T fa="هر کسی گوشی را باز کند، دال را می‌بیند." en="Anyone who opens the phone still sees Daal." />
        </p>
        <p>
          <T
            fa="اگر دیگر دال را نمی‌خواهید، برنامه را حذف کنید و به کسی که دال را برایتان فرستاده خبر بدهید تا دسترسی‌تان را ببندد."
            en="To stop, remove the app and tell your helper, so they close your access."
          />
        </p>
      </Fold>

      <InstallLinks />
    </>
  );
}
