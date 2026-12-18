import { REPO_URL } from '../catalog';
import { T } from '../lang';
import type { PageMeta } from '../layout';
import { A, ChatAdvice, Fold, InstallLinks, L, Note, Path, Step, Steps, Warn } from '../ui';

export const abroadMeta: PageMeta = {
  slug: 'abroad',
  title: ['از خارج کمک می‌کنم · دال', "I'm helping from abroad · Daal"],
  description: [
    'با برنامهٔ اندروید دال سرور راه بیندازید و برای خانواده‌تان فایل بفرستید.',
    'Set up a server with the Daal Android app and send your family their files.',
  ],
};

export function Abroad() {
  return (
    <>
      <h1>
        <T fa="از خارج کمک می‌کنم" en="I'm helping from abroad" />
      </h1>
      <p className="lede">
        <T
          fa="با برنامهٔ اندروید سرور راه بیندازید و برای خانواده‌تان فایل بفرستید."
          en="Set up servers with the Android app, then send your family their files."
        />
      </p>

      <Steps>
        <Step title={<T fa="دال را روی گوشی اندرویدتان نصب کنید." en="Install Daal on your Android phone." />}>
          <p>
            <A to="install/android">
              <T fa="راهنمای نصب اندروید" en="How to install on Android" />
            </A>
          </p>
          <p>
            <T
              fa={<>بعد <L k="onboarding.branch.publisher" /> را انتخاب کنید. ساخت رله خودش باز می‌شود.</>}
              en={<>Then choose <L k="onboarding.branch.publisher" />. The relay set-up opens by itself.</>}
            />
          </p>
          <Note>
            <T fa="رلهٔ بعدی: " en="A second relay later: " />
            <Path>
              <L k="nav.publisher" />
              <L k="pub.relays.title" />
              <L k="pub.relays.new" />
            </Path>
          </Note>
        </Step>

        <Step title={<L k="wiz.host.title" line />}>
          <p>
            <T
              fa={<>Hetzner را انتخاب کنید و بعد <L k="common.continue" />. بقیه هنوز <L k="wiz.host.soon" /> هستند.</>}
              en={<>Choose Hetzner, then <L k="common.continue" />. The others are still <L k="wiz.host.soon" />.</>}
            />
          </p>
        </Step>

        <Step title={<L k="wiz.step.cloud.title" line />}>
          <p>
            <L k="wiz.step.cloud.line" line />
          </p>
          <p>
            <T
              fa={<>اگر حساب ندارید: <L k="wiz.provider.signup" />. بعد:</>}
              en={<>No account yet: <L k="wiz.provider.signup" />. Then:</>}
            />
          </p>
          <p>
            <L k="wiz.guide.2" line />
          </p>
          <p>
            <T
              fa={<>آن را در <L k="wiz.provider.token" /> بچسبانید.</>}
              en={<>Paste it into <L k="wiz.provider.token" />.</>}
            />
          </p>
          <Warn>
            <T
              fa="این توکن را برای هیچ‌کس نفرستید. هر کس آن را داشته باشد، سرورها و هزینه‌تان دست اوست."
              en="Never send this key to anyone. It controls your servers and your bill."
            />
          </Warn>
        </Step>

        <Step title={<L k="wiz.step.plan.title" line />}>
          <p>
            <L k="wiz.plan.name.label" />
            <T
              fa=": اسمی بگذارید که خانواده بشناسد. اسم کامل کسی را ننویسید."
              en=": pick a name they will recognise. No full names."
            />
          </p>
          <Note>
            <T
              fa={<>این اسم ممکن است روی گوشی آن‌ها هم دیده شود: <L k="trust.title" vars={{ name: '…' }} /></>}
              en={<>They may see this name on their phone: <L k="trust.title" vars={{ name: '…' }} /></>}
            />
          </Note>
          <p>
            <T
              fa={<>یک سرور انتخاب کنید: <L k="wiz.plan.existing.title" /> یا <L k="wiz.plan.new.title" />. بعد <L k="common.continue" />.</>}
              en={<>Pick a server: <L k="wiz.plan.existing.title" /> or <L k="wiz.plan.new.title" />. Then <L k="common.continue" />.</>}
            />
          </p>
        </Step>

        <Step title={<L k="wiz.step.extras.title" line />}>
          <p>
            <T
              fa={<>همه را خاموش بگذارید. بعد <L k="wiz.plan.next" />.</>}
              en={<>Leave these off. Then <L k="wiz.plan.next" />.</>}
            />
          </p>
          <Note>
            <T
              fa="اگر بعداً روشنشان کنید، باید برای هر نفر فایل تازه بفرستید."
              en="Turning them on later means sending each person a new file."
            />
          </Note>
          <p>
            <T
              fa={<><L k="wiz.build.hint" line /> چند دقیقه طول می‌کشد تا دال بنویسد <L k="wiz.build.done.eyebrow" />.</>}
              en={<><L k="wiz.build.hint" line /> It takes a few minutes, until Daal shows <L k="wiz.build.done.eyebrow" />.</>}
            />
          </p>
        </Step>

        <Step title={<T fa={<>پشتیبان بگیرید: <L k="pub.backup.card.make" />.</>} en={<>Back it up: <L k="pub.backup.card.make" />.</>} />}>
          <p>
            <L k="pub.backup.warning" line />
          </p>
          <Note>
            <T
              fa={<>تا آن موقع رله <L k="pub.backup.badge.never" /> است. فقط همین گوشی می‌تواند رله را مدیریت کند.</>}
              en={<>Until then the relay shows <L k="pub.backup.badge.never" />. Only this phone can manage the relay.</>}
            />
          </Note>
        </Step>

        <Step title={<T fa="یک نفر را اضافه کنید." en="Add a person." />}>
          <p>
            <T
              fa={<>آدرس دالش را از او بخواهید (در دال: <L k="recipient.address.title" />).</>}
              en={<>Ask them for their Daal address (in Daal: <L k="recipient.address.title" />).</>}
            />
          </p>
          <p>
            <Path>
              <L k="pub.people.title" />
              <L k="pub.people.add_short" />
            </Path>
          </p>
          <p>
            <T
              fa={<><L k="pub.person.add.name" /> و <L k="pub.recipients.add.address" /> را پر کنید.</>}
              en={<>Fill in <L k="pub.person.add.name" /> and <L k="pub.recipients.add.address" />.</>}
            />
          </p>
          <Note>
            <A to="iran">
              <T fa="راهنمای کسی که در ایران است" en="The guide for the person in Iran" />
            </A>
          </Note>
        </Step>

        <Step title={<T fa="فایلش را بفرستید." en="Send their file." />}>
          <p>
            <Path>
              <L k="pub.person.send_their" />
              <L k="pub.send.share" />
            </Path>
          </p>
          <p>
            <T
              fa="فقط برای همان نفر، در پیام‌رسانی با رمزگذاری سرتاسری. هرگز در گروه یا کانال."
              en="Only to that person, in an end-to-end encrypted chat. Never in a group or a channel."
            />
          </p>
          <Note>
            <T
              fa={<>برای خانواده از <L k="pub.everyone.title" /> استفاده نکنید: نمی‌شود دسترسی یک نفر را جدا قطع کرد.</>}
              en={<>Do not use <L k="pub.everyone.title" /> for family: you cannot cut off one person.</>}
            />
          </Note>
        </Step>

        <Step title={<T fa="کلمه‌ها را با هم بررسی کنید." en="Check the words together." />}>
          <p>
            <T
              fa={<><L k="pub.send.words" /> را باز کنید و کلمه‌ها را در همان پیام‌رسان، با پیام یا تماس صوتی، با هم مقایسه کنید؛ نه با تلفن معمولی. اگر یکی بود، او <L k="trust.trust" /> را انتخاب می‌کند.</>}
              en={<>Open <L k="pub.send.words" /> and compare the words in the same chat app, by message or by a call in that app. Never a plain phone call. When they match, they choose <L k="trust.trust" />.</>}
            />
          </p>
        </Step>

        <Step title={<T fa="هزینه و سرورهای اضافه" en="Cost, and servers you don't use" />}>
          <p>
            <Path>
              <L k="nav.publisher" />
              <L k="pub.accounts.title" />
              <L k="pub.servers.title" />
            </Path>
          </p>
          <p>
            <T
              fa={<>صفحهٔ <L k="pub.servers.title" /> همهٔ سرورها را با هزینهٔ ماهانه و جمعشان نشان می‌دهد.</>}
              en={<><L k="pub.servers.title" /> lists every server with its monthly price, and the total.</>}
            />{' '}
            <L k="pub.servers.not_counted" line />
          </p>
          <p>
            <T
              fa={<>سروری که لازم ندارید: <L k="pub.servers.delete" /> و بعد <L k="pub.servers.delete.go" />.</>}
              en={<>A server you don't need: <L k="pub.servers.delete" />, then <L k="pub.servers.delete.go" />.</>}
            />
          </p>
          <Warn>
            <T
              fa="اگر کسی هنوز از آن سرور استفاده می‌کند، اتصالش قطع می‌شود. این کار برگشت ندارد."
              en="Anyone still using that server loses the connection. This cannot be undone."
            />
          </Warn>
          <p>
            <T fa="حذف یک رله، در صفحهٔ همان رله: " en="To remove a relay, on its page: " />
            <Path>
              <L k="pub.danger.title" />
              <L k="pub.danger.decommission.title" />
              <L k="pub.relays.destroy.server.title" />
            </Path>
          </p>
          <Note>
            <L k="pub.relays.destroy.local.title" />
            <T fa=": " en=": " />
            <L k="pub.relays.destroy.local.line" line />
          </Note>
        </Step>
      </Steps>

      <ChatAdvice />

      <h2>
        <T fa="سؤال‌ها" en="Questions" />
      </h2>

      <Fold title={<T fa={<>معنی <L k="pub.relays.status.working" /></>} en={<>What <L k="pub.relays.status.working" /> means</>} />}>
        <p>
          <L k="pub.health.hedge" line />
        </p>
        <p>
          <T fa="از خانواده‌تان بپرسید که وصل می‌شوند یا نه." en="Ask your family whether it connects." />
        </p>
      </Fold>

      <Fold title={<T fa="برای آن‌ها دیگر کار نمی‌کند" en="It stopped working for them" />}>
        <p>
          <T
            fa={<>اگر آدرس سرور مسدود شود و <L k="wiz.step.extras.title" /> روشن نبوده باشد، خودبه‌خود درست نمی‌شود.</>}
            en={<>If the server's address is blocked, it will not come back by itself unless <L k="wiz.step.extras.title" /> was on.</>}
          />
        </p>
        <ol>
          <li>
            <T fa="یک رلهٔ جدید بسازید." en="Make a new relay." />
          </li>
          <li>
            <T fa="برای هر نفر فایل تازه بفرستید." en="Send each person a new file." />
          </li>
          <li>
            <T fa="سرور قبلی را حذف کنید." en="Delete the old server." />
          </li>
        </ol>
        <Note>
          <T fa="برای راه‌اندازی آدرس پشتیبان (فنی، به انگلیسی): " en="Setting up a standby address (technical): " />
          <a href={`${REPO_URL}/blob/main/docs/family-relay-recipe.md`} rel="noopener noreferrer">
            family-relay-recipe.md
          </a>
        </Note>
      </Fold>

      <Fold title={<T fa="روی کامپیوتر" en="On a computer" />}>
        <p>
          <T
            fa="نسخهٔ کامپیوتر برای وصل شدن است. سرور را فقط با برنامهٔ اندروید می‌شود راه انداخت."
            en="Use the computer version to connect. Setting up servers is supported on Android only."
          />
        </p>
      </Fold>

      <InstallLinks />
    </>
  );
}
