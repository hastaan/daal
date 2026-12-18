import type { ReactNode } from 'react';
import { nameOfKind } from '../catalog';
import { T } from '../lang';
import type { PageMeta } from '../layout';
import { C, Cmd, L, Note } from '../ui';

export const linuxCliMeta: PageMeta = {
  slug: 'linux-cli',
  title: ['دستور daal در لینوکس · دال', 'The daal command on Linux · Daal'],
  description: ['فهرست کوتاه دستور daal در لینوکس.', 'A short reference for the daal command on Linux.'],
};

// Source: desktop packaging spec M2.2 and "M2 as built"
// (feat/desktop-packaging, client-shell/tauri/daal-cli). Check again when
// that branch merges.

function Row({ cmd, children }: { cmd: string; children: ReactNode }) {
  return (
    <div className="cli-row">
      <dt>
        <code dir="ltr" translate="no">
          {cmd}
        </code>
      </dt>
      <dd>{children}</dd>
    </div>
  );
}

export function LinuxCli() {
  const appimage = nameOfKind('appimage');
  return (
    <>
      <h1>
        <T fa="دستور daal در لینوکس" en="The daal command on Linux" />
      </h1>
      <p className="lede">
        <T
          fa="بسته‌های deb و rpm این دستور را نصب می‌کنند. در ویندوز این نسخه دستور daal ندارد."
          en="The deb and rpm packages install it. No daal command on Windows yet."
        />
      </p>

      <dl className="cli">
        <Row cmd="daal status">
          <T fa="وصل است یا نه." en="Connected or not." />{' '}
          <T
            fa={<>با <C>--check</C> برای اسکریپت: <C>0</C> وصل، <C>1</C> وصل نیست، <C>3</C> دال باز نیست.</>}
            en={<>With <C>--check</C> for scripts: exit <C>0</C> connected, <C>1</C> not, <C>3</C> not running.</>}
          />
        </Row>
        <Row cmd="daal connect">
          <T fa="وصل شدن." en="Connect." />
        </Row>
        <Row cmd="daal disconnect">
          <T fa="قطع اتصال." en="Disconnect." />
        </Row>
        <Row cmd="daal import FILE">
          <T
            fa="افزودن فایل. اگر پنجرهٔ دال باز است (یا این دستور آن را باز کند)، فایل به پنجره می‌رود و کلمه‌ها همان‌جا بررسی می‌شوند."
            en="Add a file. When the Daal window app runs (this starts it if needed), the file goes to the window and the words are checked there."
          />
        </Row>
        <Row cmd="daal trust FP">
          <T
            fa={<>فقط وقتی دال با <C>daal run</C> اجرا شده: وقتی <C>import</C> کلمه‌های تأیید را چاپ کرد و یکی بودند.</>}
            en={<>Only with <C>daal run</C>: after <C>import</C> printed the check words and they match.</>}
          />
        </Row>
        <Row cmd="daal routes">
          <T fa="راه‌های این کامپیوتر." en="The routes on this computer." />
        </Row>
        <Row cmd="daal use auto">
          <T fa="انتخاب راه با خود دال، یا یک راه با شناسه‌اش." en="Let Daal pick the route, or name one by its ID." />
        </Row>
        <Row cmd="daal proxy">
          <T
            fa={<>آدرس پروکسی (<C>127.0.0.1:PORT</C>) برای برنامه‌هایی که دستی تنظیم می‌کنید.</>}
            en={<>The proxy address (<C>127.0.0.1:PORT</C>) for apps you set by hand.</>}
          />
        </Row>
        <Row cmd="daal open">
          <T fa="باز کردن پنجره." en="Open the window." />
        </Row>
        <Row cmd="daal quit">
          <T fa="بستن کامل دال؛ پروکسی سیستم به حالت قبل برمی‌گردد." en="Quit Daal; the system proxy goes back to how it was." />
        </Row>
        <Row cmd="daal restore-proxy">
          <T fa="اگر دال ناگهان بسته شد و اینترنت قطع ماند." en="If Daal closed suddenly and the internet stays cut." />
        </Row>
        <Row cmd="daal run">
          <T
            fa={<>دال بدون پنجره. به پروکسی سیستم دست نمی‌زند، مگر با <C>--system-proxy</C>.</>}
            en={<>Daal without a window. It leaves the system proxy alone unless given <C>--system-proxy</C>.</>}
          />
        </Row>
      </dl>

      <h2>
        <T fa="برای همهٔ دستورها" en="With any command" />
      </h2>
      <p>
        <C>--json</C> · <C>--lang fa</C> · <C>--lang en</C>
      </p>

      <h2>
        <T fa="به‌صورت سرویس" en="As a service" />
      </h2>
      <Cmd>systemctl --user enable --now daal</Cmd>
      <p>
        <T
          fa="سرویس با خروج از حساب کاربری متوقف می‌شود، مگر:"
          en="It stops when you log out, unless:"
        />
      </p>
      <Cmd>{'loginctl enable-linger "$USER"'}</Cmd>
      <Note>
        <T
          fa={<>یا سرویس، یا <L k="settings.autostart" />؛ هر دو با هم نه. هر بار فقط یک دال اجرا می‌شود.</>}
          en={<>Use the service or <L k="settings.autostart" />, not both. Only one Daal runs at a time.</>}
        />
      </Note>
      <Note>
        <T fa="با فایل ورودی از stdin: " en="Reading a file from stdin: " />
        <C>daal import -</C>
        <T fa=" (فقط وقتی دال با " en=" (only with " />
        <C>daal run</C>
        <T fa=" اجرا شده)." en=")." />
      </Note>

      <h2>AppImage</h2>
      <Cmd>{`./${appimage} --appimage-extract-and-run status`}</Cmd>
    </>
  );
}
