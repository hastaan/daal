import { nameOfKind } from '../catalog';
import { PlatformFiles } from '../downloads';
import { T } from '../lang';
import type { PageMeta } from '../layout';
import { A, C, Cmd, Fold, L, Note, Step, Steps, Warn } from '../ui';

export const installLinuxMeta: PageMeta = {
  slug: 'install/linux',
  title: ['نصب روی لینوکس · دال', 'Install on Linux · Daal'],
  description: ['نصب دال روی لینوکس: deb، rpm یا AppImage.', 'Installing Daal on Linux: deb, rpm or AppImage.'],
};

export function InstallLinux() {
  const deb = nameOfKind('deb');
  const rpm = nameOfKind('rpm');
  const appimage = nameOfKind('appimage');
  return (
    <>
      <h1>
        <T fa="نصب روی لینوکس" en="Install on Linux" />
      </h1>
      <p className="lede">
        <T fa="۶۴ بیتی، Ubuntu 22.04 یا Debian 12 یا جدیدتر." en="64-bit, Ubuntu 22.04 / Debian 12 or newer." />
      </p>

      <Steps>
        <Step title={<T fa="بستهٔ مناسب را بگیرید." en="Get the right package." />}>
          <ul>
            <li>
              <C>.deb</C>
              <T fa=": Ubuntu، Debian، Mint" en=": Ubuntu, Debian, Mint" />
            </li>
            <li>
              <C>.rpm</C>
              <T fa=": Fedora (هنوز امتحان نشده)" en=": Fedora (not tested yet)" />
            </li>
            <li>
              <C>.AppImage</C>
              <T fa=": بدون نصب" en=": no install" />
            </li>
          </ul>
          <PlatformFiles platform="linux" />
        </Step>
        <Step title={<T fa="نصب کنید." en="Install." />}>
          <Cmd>{`sudo apt install ./${deb}`}</Cmd>
          <Cmd>{`sudo dnf install ./${rpm}`}</Cmd>
          <p>
            <T fa="AppImage:" en="AppImage:" />
          </p>
          <Cmd>{`chmod +x ${appimage}\n./${appimage}`}</Cmd>
        </Step>
        <Step
          title={
            <T
              fa="دال را از منوی برنامه‌ها باز کنید."
              en="Open Daal from the app menu."
            />
          }
        >
          <p>
            <A to="iran">
              <T fa="بعد از نصب: افزودن فایل و اتصال" en="After installing: add your file and connect" />
            </A>
          </p>
        </Step>
        <Step title={<T fa="آیکون دال" en="The Daal icon" />}>
          <p>
            <T
              fa={<>اگر آیکون دیده شود، با بستن پنجره، دال بسته نمی‌شود. بار اول دال می‌گوید <L k="tray_still_running_linux" /></>}
              en={<>If the icon shows, closing the window keeps Daal running. The first time, Daal says <L k="tray_still_running_linux" /></>}
            />
          </p>
          <p>
            <T
              fa={<>برای بستن کامل: <L k="tray_quit" /> در منوی آیکون.</>}
              en={<>To quit fully: <L k="tray_quit" /> in the icon's menu.</>}
            />
          </p>
          <p>
            <T
              fa="GNOME برای آیکون به افزونهٔ AppIndicator نیاز دارد (Ubuntu آن را دارد). بدون آیکون، با بستن پنجره دال هم بسته می‌شود و اتصال قطع می‌شود."
              en="GNOME needs the AppIndicator extension for the icon (Ubuntu has it). Without the icon, closing the window quits Daal and disconnects."
            />
          </p>
        </Step>
        <Step title={<T fa="پروکسی سیستم" en="The system proxy" />}>
          <p>
            <T
              fa="روی GNOME، Unity، Cinnamon، Budgie و MATE دال خودش پروکسی سیستم را تنظیم می‌کند. روی KDE، XFCE یا LXQt آدرسی نشان می‌دهد که باید دستی بگذارید."
              en="On GNOME, Unity, Cinnamon, Budgie and MATE, Daal sets the system proxy for you. On KDE, XFCE or LXQt it shows an address to set by hand."
            />
          </p>
          <p>
            <L k="conn.proxy.on" line />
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

      <p>
        <T fa="بسته‌ها دستور " en="The packages add the " />
        <C>daal</C>
        <T fa=" را هم اضافه می‌کنند: " en=" command: " />
        <A to="linux-cli">
          <T fa="دستور daal" en="the daal command" />
        </A>
      </p>

      <h2>
        <T fa="اگر مشکلی پیش آمد" en="If something goes wrong" />
      </h2>

      <Fold title={<T fa="AppImage باز نمی‌شود" en="The AppImage does not open" />}>
        <p>
          <T fa="Ubuntu 22.04:" en="Ubuntu 22.04:" />
        </p>
        <Cmd>sudo apt install libfuse2</Cmd>
        <p>
          <T fa="Ubuntu 24.04 و جدیدتر:" en="Ubuntu 24.04 and newer:" />
        </p>
        <Cmd>sudo apt install libfuse2t64</Cmd>
        <p>
          <T fa="یا بدون آن:" en="Or without it:" />
        </p>
        <Cmd>{`./${appimage} --appimage-extract-and-run`}</Cmd>
        <Warn>
          <T fa={<>بستهٔ <C>fuse</C> را نصب نکنید: در Ubuntu 22.04 ممکن است دسکتاپ را پاک کند.</>} en={<>Do not install the <C>fuse</C> package: on Ubuntu 22.04 it can remove the desktop.</>} />
        </Warn>
      </Fold>

      <Fold title={<T fa="دال رمز می‌خواهد" en="Daal asks for a password" />}>
        <p>
          <T
            fa={<>اگر سیستم شما جای امنی برای کلیدها (keyring) ندارد، دال آدرستان را با رمز نگه می‌دارد: <L k="recipient.address.custody.session_passphrase" />.</>}
            en={<>If your system has no keyring, Daal keeps your address under a password: <L k="recipient.address.custody.session_passphrase" />.</>}
          />
        </p>
        <p>
          <T
            fa="رمزی با حداقل ۶ حرف بگذارید و نگهش دارید. دال ممکن است بعداً دوباره آن را بخواهد."
            en="Choose a password of 6 characters or more, and keep it. Daal may ask for it again later."
          />
        </p>
      </Fold>

      <Fold title={<T fa="Fedora و GNOME ساده" en="Fedora and plain GNOME" />}>
        <p>
          <T
            fa="بدون افزونهٔ AppIndicator آیکون دال دیده نمی‌شود و با بستن پنجره، دال هم بسته می‌شود. بستهٔ rpm هنوز روی Fedora امتحان نشده."
            en="Without the AppIndicator extension the Daal icon does not show, and closing the window quits Daal. The rpm is not tested on Fedora yet."
          />
        </p>
      </Fold>

      <Fold title={<T fa="بعد از بسته شدن ناگهانی دال، اینترنت قطع شد" en="The internet stopped after Daal closed suddenly" />}>
        <p>
          <T fa="دال را یک بار باز کنید، یا:" en="Open Daal once, or run:" />
        </p>
        <Cmd>daal restore-proxy</Cmd>
      </Fold>

      <Note>
        <A to="verify">
          <T fa="بررسی فایل دانلودشده" en="Check a download" />
        </A>
      </Note>
    </>
  );
}
