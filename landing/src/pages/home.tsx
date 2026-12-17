import { Downloads } from '../downloads';
import { T } from '../lang';
import type { PageMeta } from '../layout';
import { A, Fold } from '../ui';

export const homeMeta: PageMeta = {
  slug: '',
  title: ['دال', 'Daal'],
  description: [
    'دال شما را از راه سروری در خارج به اینترنت آزاد وصل می‌کند؛ سروری که یکی از نزدیکانتان اجاره کرده.',
    'Daal connects you to the open internet through a server abroad that someone close to you rents.',
  ],
};

export function Home() {
  return (
    <>
      <section className="hero">
        <h1>
          <T fa="دال" en="Daal" />
        </h1>
        <p className="lede">
          <T
            fa="دال شما را از راه سروری در خارج به اینترنت آزاد وصل می‌کند؛ سروری که یکی از نزدیکانتان اجاره کرده."
            en="Daal connects you to the open internet through a server abroad that someone close to you rents."
          />
        </p>
      </section>

      <div className="paths">
        <A to="iran">
          <span className="path-card">
            <span className="path-title">
              <T fa="در ایران هستم" en="I'm in Iran" />
            </span>
            <span className="path-line">
              <T fa="نصب، افزودن فایل، اتصال" en="Install, add your file, connect" />
            </span>
          </span>
        </A>
        <A to="abroad">
          <span className="path-card">
            <span className="path-title">
              <T fa="از خارج کمک می‌کنم" en="I'm helping from abroad" />
            </span>
            <span className="path-line">
              <T fa="راه‌اندازی سرور و فرستادن فایل" en="Set up a server, send the files" />
            </span>
          </span>
        </A>
      </div>

      <Downloads />

      <section aria-labelledby="what-title">
        <h2 id="what-title">
          <T fa="دال چه می‌کند و چه نمی‌کند" en="What Daal does and does not do" />
        </h2>
        <div className="two">
          <div>
            <h3>
              <T fa="چه می‌کند" en="What it does" />
            </h3>
            <ul className="facts">
              <li>
                <T
                  fa="ارتباط گوشی یا کامپیوتر شما با آن سرور را رمزگذاری می‌کند."
                  en="It encrypts the traffic between your device and that server."
                />
              </li>
              <li>
                <T
                  fa="سعی می‌کند این ارتباط شبیه وب‌گردی معمولی باشد."
                  en="It tries to make that traffic look like ordinary web browsing."
                />
              </li>
            </ul>
          </div>
          <div>
            <h3>
              <T fa="چه نمی‌کند" en="What it does not do" />
            </h3>
            <ul className="facts facts-not">
              <li>
                <T
                  fa="پنهان نمی‌کند که به سروری در خارج وصل هستید."
                  en="It does not hide that you connect to a server abroad."
                />
              </li>
              <li>
                <T
                  fa="شما را ناشناس نمی‌کند. سرور، کسی که آن را راه انداخته و شرکت میزبانی‌اش آی‌پی شما و نام سایت‌هایی را که باز می‌کنید می‌بینند."
                  en="It does not make you anonymous. The server, the person who runs it and its hosting company can see your IP address and the names of the sites you open."
                />
              </li>
              <li>
                <T
                  fa="خودش را پنهان نمی‌کند. هر کسی گوشی یا کامپیوترتان را ببیند، دال را می‌بیند."
                  en="It does not hide itself. Anyone who looks at your phone or computer can see Daal."
                />
              </li>
              <li>
                <T fa="دال Tor نیست." en="It is not Tor." />
              </li>
            </ul>
          </div>
        </div>
        <p>
          <T
            fa="سازندگان دال سروری ندارند و چیزی جمع نمی‌کنند. برنامه خودش گزارشی نمی‌فرستد."
            en="The Daal project runs no server and collects nothing. The app sends no report by itself."
          />
        </p>
        <Fold title={<T fa="جزئیات" en="Details" />}>
          <ul>
            <li>
              <T
                fa="روی کامپیوتر فقط مرورگرها و برنامه‌هایی که از پروکسی سیستم استفاده می‌کنند، با دال وصل می‌شوند. سایت‌های ‎.ir‎ و شبکهٔ خانه مستقیم وصل می‌شوند، نه از راه دال."
                en="On a computer, only browsers and apps that use the system proxy go through Daal. Iranian sites (.ir) and your home network go direct, not through Daal."
              />
            </li>
            <li>
              <T
                fa="اگر سرور راه‌های دیگری هم داشته باشد، شرکت‌های پشت آن‌ها (مثلاً Cloudflare) هم همین‌ها را می‌بینند."
                en="If your helper set up extra ways in, the companies behind them (for example Cloudflare) can see the same."
              />
            </li>
            <li>
              <T
                fa="وقتی دال وصل نیست، همه‌چیز مستقیم و بدون دال وصل می‌شود."
                en="When Daal is not connected, everything goes out directly."
              />
            </li>
            <li>
              <T
                fa="وقتی دال دنبال آدرس تازه می‌گردد، ممکن است مستقیم سراغ سرویس‌های عمومی مثل GitHub برود."
                en="When Daal looks for a new address, it may contact public services such as GitHub directly."
              />
            </li>
            <li>
              <T
                fa="اگر ارتباط اینترنت با خارج کاملاً قطع شود، از دال هم کاری برنمی‌آید."
                en="If the international internet is cut completely, Daal cannot work."
              />
            </li>
          </ul>
        </Fold>
      </section>
    </>
  );
}
