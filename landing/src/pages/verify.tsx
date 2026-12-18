import { WINDOWS_SHOWN, filesFor, nameOfKind, shownPlatforms } from '../catalog';
import { T } from '../lang';
import type { PageMeta } from '../layout';
import { Cmd, Note, Warn } from '../ui';

export const verifyMeta: PageMeta = {
  slug: 'verify',
  title: ['بررسی فایل دانلودشده · دال', 'Check a download · Daal'],
  description: ['فایل دانلودشدهٔ دال را با SHA-256 بررسی کنید.', 'Check the SHA-256 of a Daal file.'],
};

export function Verify() {
  const exe = nameOfKind('win-full');
  const deb = nameOfKind('deb');
  const files = shownPlatforms().flatMap((p) => filesFor(p));
  return (
    <>
      <h1>
        <T fa="بررسی فایل دانلودشده" en="Check a download" />
      </h1>
      <p className="lede">
        <T
          fa="با این بررسی مطمئن می‌شوید فایلتان همان فایل این صفحه است."
          en="This shows your file is the one listed here."
        />
      </p>

      {WINDOWS_SHOWN && (
        <>
          <h2>
            <T fa="ویندوز" en="Windows" />
          </h2>
          <p>
            <T fa="در PowerShell:" en="In PowerShell:" />
          </p>
          <Cmd>{`cd ~\\Downloads\nGet-FileHash .\\${exe}`}</Cmd>
          <p>
            <T fa="یا در Command Prompt:" en="Or in Command Prompt:" />
          </p>
          <Cmd>{`cd %USERPROFILE%\\Downloads\ncertutil -hashfile ${exe} SHA256`}</Cmd>
        </>
      )}

      <h2>
        <T fa="لینوکس" en="Linux" />
      </h2>
      <Cmd>{`cd ~/Downloads\nsha256sum ${deb}`}</Cmd>

      <h2>
        <T fa="اندروید" en="Android" />
      </h2>
      <p>
        <T
          fa="گوشی پیش از نصب نمی‌تواند SHA-256 فایل را نشان دهد. آن را روی یک کامپیوتر بررسی کنید، یا فایل را فقط از کسی بگیرید که دال را برایتان می‌فرستد، در پیام‌رسانی با رمزگذاری سرتاسری."
          en="A phone cannot show a file's SHA-256 before installing. Check it on a computer, or get the file only from your helper, in an end-to-end encrypted chat."
        />
      </p>

      <h2>
        <T fa="مقایسه" en="Compare" />
      </h2>
      <p>
        <T
          fa="کدی را که دیدید با SHA-256 همان فایل در این صفحه، یا با کدی که برایتان فرستاده‌اند، مقایسه کنید. حروف بزرگ و کوچک فرقی ندارد."
          en="Compare what you see with the SHA-256 under that file on this page, or with the one your helper sent. Capital or small letters do not matter."
        />
      </p>
      <Warn>
        <T fa="اگر فرق داشت، نصب نکنید." en="If it differs, do not install." />
      </Warn>
      <Note>
        <T
          fa="کد این صفحه از همان GitHub می‌آید که فایل از آن می‌آید. این بررسی فایل خراب یا عوض‌شده در راه را نشان می‌دهد، نه حسابی در GitHub را که دست کس دیگری افتاده باشد."
          en="The hash on this page comes from the same GitHub as the file. It catches a broken or swapped download, not a GitHub account that someone else controls."
        />
      </Note>

      {files.length > 0 && (
        <>
          <h2>
            <T fa="فایل‌های این نسخه" en="This release's files" />
          </h2>
          <dl className="hashes" dir="ltr" translate="no">
            {files.map((f) => (
              <div key={f.name}>
                <dt>{f.name}</dt>
                <dd>{f.sha256}</dd>
              </div>
            ))}
          </dl>
        </>
      )}
    </>
  );
}
