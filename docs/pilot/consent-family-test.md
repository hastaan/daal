# Consent text for the family test

**Status: draft for the owner (item PILOT-2). Written 2026-12-05, wave
2.** It replaces `consent-template.md`, which was written for publishers
in an older pilot and stays as history.

Three parts: the text for the person inside Iran in Persian (part 1), the
same in English (part 2), and what the publisher undertakes (part 3).
Part 1 was written in Persian by the Persian editor, following
`docs/style/farsi.md`. It is not a translation of part 2, but it says the
same things in the same order.

Words in ‹…› are for the owner to fill in.

## Open questions for the owner

1. **How a yes is given.** Draft: the person writes «خواندم و موافقم» ("I
   have read it and I agree") in the chat. No signature, no real name on
   any paper. Is a chat message enough for you?
2. **The sentence about the law.** The draft says that using a tool like
   this can cause trouble in Iran and that we cannot weigh that for the
   person. It names no law and no penalty, because nobody on the project
   can state them with authority. Do you want it stronger, or checked by
   someone who knows?
3. **The relay log sentence.** As in the page: true for today's relay
   release, to be removed when the family relays are relay-v1.7.0 and the
   quiet journal is proven (`../threat-model/threat-model-v1.md`, open
   question 1).
4. **‹length›.** The length of the test (`family-test-plan.md`, question
   2).
5. **The name-server sentence.** The risks name, as a point of its own,
   that the operator's name server can see a question for a name under
   your own domain. It is not a test name and the person does not start
   it: Daal asks by itself whenever it cannot connect
   (`core/refresh/carrier_dns.go`). "Update test" asks
   the same name. Wave 4 adds a run of the backup update routes to the
   network test, with its own sentence (item CARRIER-CONSENT). Lane 6D
   checks the wording against the wave 4 screen.
6. **Cloudflare.** The risks name Cloudflare, because the recipe sets
   the Cloudflare way in up for every family relay
   (`../family-relay-recipe.md`, step 3). Delete the sentence only if
   that step leaves the recipe. See the threat model, open question 2.
7. **Under-age family members.** The draft assumes an adult. Say if that
   is not so.

---

## Part 1. For the person inside Iran (Persian)

**متن از اینجا شروع می‌شود**

# رضایت‌نامهٔ آزمایش دال

این متن را پیش از نصب بخوانید. اگر با همه‌اش موافق بودید، در همین گفتگو بنویسید «خواندم و موافقم». هر وقت پشیمان شدید کافی است بگویید؛ لازم نیست دلیلی بیاورید.

## این آزمایش چیست

دال برنامه‌ای است برای وصل شدن به اینترنتِ بدون فیلتر. ‹نام› سروری در خارج از ایران اجاره کرده و شما با گوشی خودتان به آن وصل می‌شوید. می‌خواهیم ببینیم دال داخل ایران کار می‌کند یا نه. تا امروز کسی آن را داخل ایران امتحان نکرده است.

مدت آزمایش: ‹مدت›.

## چه خطرهایی دارد

- استفاده از چنین برنامه‌ای در ایران ممکن است برایتان دردسر درست کند. ما نمی‌توانیم بگوییم این خطر برای شما چقدر است. شما شرایط خودتان را بهتر می‌دانید و تصمیم با خودتان است.

- شرکت اینترنت می‌بیند که گوشی شما به سروری در خارج وصل است، ولی نمی‌بیند داخل این اتصال چه می‌گذرد. ممکن است این اتصال را بشناسند یا ببندند.

- دال قفل جداگانه ندارد و با اسم و آیکون خودش روی گوشی است. هر کس گوشیِ بازِ شما را ببیند، می‌فهمد که دال را دارید.

- سرور آدرس اینترنتی (IP) گوشی شما و اسم سایت‌هایی را که باز می‌کنید می‌بیند و فعلاً ثبت می‌کند و پیش خودش نگه می‌دارد. اختیار سرور دست ‹نام› است، و شرکتی که سرور را اجاره داده هم می‌تواند به داخلش دسترسی پیدا کند. در یکی از راه‌هایی که دال از آن استفاده می‌کند، شرکتی به اسم Cloudflare هم همان چیزهایی را می‌بیند که سرور می‌بیند.

- هر وقت دال نتواند وصل شود، خودش دنبال آدرس تازه می‌گردد. در این حالت DNS اپراتورتان می‌تواند ببیند که این گوشی اسمی را از دامنهٔ خودِ ‹نام› پرسیده است.

- «تست شبکه» و «تست به‌روزرسانی» را وقتی می‌گیرید که دال وصل نیست. در آن چند دقیقه گوشی شما مستقیم به چند سایت شناخته‌شده و به سرور آزمایشی سر می‌زند. «تست به‌روزرسانی» همان اسمِ بند قبل را هم می‌پرسد. اگر با این کار راحت نیستید، این تست‌ها را نگیرید؛ چیزی در دال عوض نمی‌شود.

## چه چیزهایی به دست ‹نام› می‌رسد

- اینکه دال وصل شد یا نه، و جمله‌ای که روی صفحه نشان داد.

- گزارش «تست شبکه»، فقط اگر خودتان «ارسال گزارش» را انتخاب کنید. این گزارش قفل‌شده است و فقط ‹نام› می‌تواند بازش کند. در آن شمارهٔ موبایل، آدرس IP، اسم Wi-Fi و ساعت دقیق نیست.

- چیز دیگری از گوشی شما بیرون نمی‌رود. خود دال هیچ گزارشی برای هیچ‌کس نمی‌فرستد.

در برگه‌ای که ‹نام› از نتیجهٔ آزمایش پر می‌کند، اسم شما، شماره‌تان، شهرتان و سایت‌هایی که باز کرده‌اید نوشته نمی‌شود.

## اگر خواستید تمام کنید

به ‹نام› بگویید و برنامه را از گوشی حذف کنید. ‹نام› همان موقع دسترسی شما را روی سرور می‌بندد. اگر بخواهید، هر چه از این آزمایش دربارهٔ شما نوشته شده هم پاک می‌شود.

اگر گوشی‌تان گم شد یا دست کس دیگری افتاد، هر طور که می‌توانید به ‹نام› خبر بدهید تا دسترسی‌تان بسته شود.

## قول‌هایی که نمی‌دهیم

قول نمی‌دهیم که دال وصل شود، وصل بماند، یا کسی نفهمد که از آن استفاده می‌کنید.

**پایان متن**

---

## Part 2. For the person inside Iran (English)

**The text starts here.**

# Consent for the Daal test

Read this before you install. If you agree with all of it, write "I have
read it and I agree" in this chat. Whenever you change your mind, just
say so. You do not need to give a reason.

## What this test is

Daal is an app for reaching the internet without filtering. ‹name› rented
a server outside Iran, and you connect to it with your own phone. We want
to see whether Daal works inside Iran. Until today nobody has tried it
inside Iran.

Length of the test: ‹length›.

## The risks

- Using an app like this in Iran may cause you trouble. We cannot say how
  large that risk is for you. You know your own situation better, and the
  decision is yours.
- Your internet company sees that your phone is connected to a server
  abroad. It does not see what happens inside that connection. They may
  recognise the connection, or block it.
- Daal has no lock of its own, and it is on the phone under its own name
  and icon. Anyone who sees your unlocked phone knows you have Daal.
- The server sees your phone's internet address (IP) and the names of the
  sites you open, and for now it keeps them in its own log. The server is
  in ‹name›'s hands, and the company that rents it out can also get into
  it. On one of the ways Daal uses, a company called Cloudflare sees the
  same as the server.
- When Daal cannot connect it looks for a new address by itself. Your
  operator's name server can then see that this phone asked for a name
  under ‹name›'s own domain.
- You run "Network test" and "Update test" while Daal
  is not connected. For those few minutes your phone goes directly to a
  few well-known sites and to the test server. "Update test"
  also asks for the name of the point before this one. If you
  are not comfortable with that, do not run these tests. Nothing in Daal
  changes.

## What reaches ‹name›

- Whether Daal connected, and the sentence it showed on the screen.
- The "Network test" report, only if you yourself choose "Send report".
  The report is locked and only ‹name› can open it. It has no mobile
  number, IP address, Wi-Fi name or exact time.
- Nothing else leaves your phone. Daal itself sends no report to anyone.

The sheet ‹name› fills in about the test holds no name, no number, no
city and none of the sites you opened.

## If you want to stop

Tell ‹name› and remove the app from your phone. ‹name› closes your access
on the server right then. If you ask, everything written about you for
this test is deleted too.

If your phone is lost or ends up in someone else's hands, tell ‹name› any
way you can, so that your access is closed.

## What we do not promise

We do not promise that Daal connects, that it stays connected, or that
nobody finds out you use it.

**The text ends here.**

---

## Part 3. What the publisher undertakes

The publisher is the relative abroad. In the family test this is the
owner. By sending the app to a person, the publisher undertakes:

1. To send the page and this consent text first, and the app only after
   a yes.
2. To send the app, the address and the file only the agreed way
   (`install-handover.md`).
3. To build the person's relay from the current release, by the recipe
   (`../family-relay-recipe.md`), on accounts made only for this.
4. To write nothing about the person outside the app except the result
   sheet, and nothing in the sheet that names or places them
   (`family-test-plan.md`).
5. To remove the person's access at once when they ask, and when their
   phone is lost or taken.
6. To tell the person when something changes their risk: the publisher's
   own phone is lost, an account is closed or taken over, a file went to
   the wrong place, or a fault is found that exposes them.
7. To delete the throwaway relay of the early reading the same day.
8. To keep the names the files point at for 180 days after the last file
   that named them (`publisher.md`).
9. To have read the threat model and to accept its section 6 as the
   limits of this test (`../threat-model/threat-model-v1.md`).

## Where each claim was checked

| Claim in the consent text | Read from |
|---|---|
| Not tried inside Iran | items FP-5, NT-IRAN |
| What the internet company sees | threat model 3.1; `docs/prober-audit.md` |
| No lock; own name and icon | `core/abi/abi.go:341-357`; decision 22; `client-shell/tauri/src-tauri/tauri.conf.json` |
| What the server sees and keeps | `publisher/deploy/relayconf/relayconf.go:233`; sing-box 1.13.12 source; threat model 3.4 |
| Cloudflare sees the same on one route | `specs/relaypack-v1.md`, "Stated limit" of the CDN endpoint; `cmd/daal-relay-mgmt/singbox_cdn.go`; threat model 3.5; `docs/family-relay-recipe.md` step 3 |
| Daal looks for a new address by itself, and the operator's name server sees a name under the publisher's own domain | `core/refresh/carrier_dns.go:1-12` (the resolver the network gave the phone; six names under the publisher's zone) and `:26-28` (asked only while no route is up); `bundle/go/bundle/update_note.go`, `DNSNoteNames`; threat model 3.1 |
| The two tests run while Daal is not connected | `netTest.consent.before`, `files.check.connected` |
| The phone goes to a few known names and the test relay | `netTest.consent.connectsTo`, `netTest.consent.resolver`; `specs/field-probe-v2.md` probe list |
| "Update test" asks the same name, not a test name | `specs/update-ladder-v2.md` §4.2 (the DNS reader asks the phone's own resolver for the real note name); threat model 3.1; item CARRIER-CONSENT is the wave 4 sentence for the network test |
| The report is locked, and what it leaves out | `netTest.summary.privacy` ("Only {name} can open the report."; the screen no longer lists what the report leaves out since CALM-TEXT (2026-12-09)); `bundle/go/fieldreport/report.go:13-14` |
| Daal sends nothing by itself | `docs/security/project-security-principles.md` |
| Access can be closed at once | `pub.people.relay_only.confirm.body` |
| Persian quotes «تست شبکه», «تست به‌روزرسانی», «ارسال گزارش» | `netTest.title`, `files.check.action`, `netTest.send` in `client-ui/src/i18n/d2/d2-extra.fa.json` |
