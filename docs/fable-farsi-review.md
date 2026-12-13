# Persian waiting for Fable

Persian written by a stand-in while Fable is away. Each key below has a
draft value in the catalogs; Fable reads it in context, rewrites it if it
does not read like a native app (docs/style/farsi.md), and removes the
line. Nothing on this list goes to the family before Fable's pass.

Source of truth: client-shared/i18n/*.json (mirrored into
client-ui/src/i18n/d2 by tools/sync-i18n.mjs). One line per key.

## Wave 7 (2026-12-11, stubbed by L0 before the lanes branched)

- home.always_on.line: draft, needs Fable review (F17-D nudge)
- home.always_on.turn_on: draft, needs Fable review (F17-D nudge button)
- home.always_on.dismiss: draft, needs Fable review (F17-D nudge)
- home.always_on.more: draft, needs Fable review (F17-D, behind Details; names Android's own labels for Always-on VPN and Block connections without VPN, check them on a Persian phone)
- conn.recovery.retry_way: draft, needs Fable review (F9)
- files.refresh.unchanged_at: draft, needs Fable review (F14)
- files.check.why.no_resolver: draft, needs Fable review (WALK-DNS-why, Details)
- files.check.why.budget: draft, needs Fable review (WALK-DNS-why, Details)
- home.always_on.battery: draft, needs Fable review (F17-D, now the line of Home's own one-time battery row; added by L5r)
- home.battery.allow: draft, needs Fable review (F17-D, the battery row's button; added by L5r repair)
- files.check.why.not_held: draft, needs Fable review (WALK-DNS-why, Details)
- files.check.why.route_up: draft, needs Fable review (WALK-DNS-why, Details; same words as files.check.connected)
- pub.health.addr.standby_dead: draft, needs Fable review (F19)
- pub.health.addr.in_use_dead: draft, needs Fable review (F19)
- pub.relays.kept.old_dead: draft, needs Fable review (F19, kept card)
- pub.relays.destroy.reserved: draft, needs Fable review (F20 delete sheet)
- pub.relays.destroy.gives_back: draft, needs Fable review (F20 delete sheet)
- pub.danger.address.unavailable.too_old: draft, needs Fable review (W3-11)
- pub.setup.recover.also_yours: draft, needs Fable review (PA-2)
- pub.rotate.next.e_custody_locked: draft, needs Fable review (LOCKED-ONE-FORM: now the same sentence as pub.fail.locked)
- pub.setup.recover.why.custody_locked: draft, needs Fable review (LOCKED-ONE-FORM)
- wiz.build.fail.keys_changed: draft, needs Fable review (TW-15d review: the setup failure screen, which has only Try again)
- files.refresh.clock: draft, needs Fable review (CLOCK-REASON: a signed answer refused only for the phone's date)
- files.check.clock: draft, needs Fable review (CLOCK-REASON, the backup-routes check)
- pub.health.addr.in_use_wrong_server: draft, needs Fable review (F19: another server answers on the address people dial)
- pub.relays.kept.mismatch_line: draft, needs Fable review (KEPT-ID-CHECK: stored address pair does not match the provider)
- pub.relays.kept.result.address_mismatch: draft, needs Fable review (KEPT-ID-CHECK)

## Wave 7, papers (not the catalogs)

- docs/pilot/recipient-fa.md, "تنظیم باتری": the new lines on Home's battery question and Samsung's Never sleeping apps. The Samsung menu names are guesses until a Persian One UI phone is read (phone-checklist, "The battery setting", step 5).

## Wave 7, lane L1 (Android strings, not the catalogs)

- daal_vpn_note_off (client-shell/tauri/plugins/daal-platform/android/src/main/res/values-fa/strings.xml): draft, needs Fable review (F17 notification when Android stopped Daal and it could not start again; English "Off. Tap to connect.", written without an imperative)
- daal_vpn_note_off_open (client-shell/tauri/plugins/daal-platform/android/src/main/res/values-fa/strings.xml): draft, needs Fable review (F17 notification when Daal is off and a tap opens the app instead of connecting: no VPN permission, or nothing to connect with; English "Off.")

## Walk on relay-v1.7.1 (2026-12-12)

- files.way.use_only «فقط همین راه» and files.way.use_only_now «اتصال فقط با این راه» (client-ui/src/i18n/d2/d2-extra.fa.json): the same action reads two ways on neighbouring way rows (AnyTLS and Naive). Pick one wording, or make the difference (keep vs. this once) plain.

## Wave 8 (2026-12-12)

- add.code.no_match_or_no_standby (client-shared/i18n/d2-extra.fa.json): draft, needs Fable review (lane A, COLD-CODE-WORDING: the standby code line when a code opens nothing and an older file without a standby is held; names both cases in one line)
- pub.people.badge.needs_new_file (client-shared/i18n/d2-extra.fa.json): draft, needs Fable review (lane C, PERSON-READY-AFTER-CHANGE: badge on a person's row whose file names an address or disguise the relay has left)
- pub.people.state.needs_new_file (client-shared/i18n/d2-extra.fa.json): draft, needs Fable review (lane C: the same row's state line, read by screen readers)
- pub.danger.advice.health.working (client-shared/i18n/d2-extra.fa.json): draft, needs Fable review (lane C, HELP-CHOOSE-BLIND: Help me choose when health is fine and no failure is recorded)
- pub.danger.advice.health.ways_failing (client-shared/i18n/d2-extra.fa.json): draft, needs Fable review (lane C: under "Daal suggests: change the disguise" when the address answers but some ways do not)
- pub.danger.advice.health.standby_dead (client-shared/i18n/d2-extra.fa.json): draft, needs Fable review (lane C: the step under "The standby address does not answer.")
- pub.danger.advice.health.use_standby (client-shared/i18n/d2-extra.fa.json): draft, needs Fable review (lane C: the step under "Address … does not answer." when the standby answers; an instruction, check the imperative against docs/style/farsi.md)
- pub.relays.destroy.write_down.many (client-shared/i18n/d2-extra.fa.json): draft, needs Fable review (lane C: delete sheet, "Remove from Daal only", when more than one address is listed; plural of the existing write-down line)

## Wave 9

- pub.danger.address.field.fip_standby «آدرس یدکیِ رله است. یکی دیگر وارد کنید.» (client-shared/i18n/d2-extra.fa.json): draft, needs Fable review (lane A, STANDBY-ID-AS-NEW: the field line when the standby's id is typed as the new address; follows fip_kept and «آدرس یدکی»)
- pub.relays.kept.wait.code «اول کد آدرس یدکی را برای همه بفرستید.» (client-shared/i18n/d2-extra.fa.json): draft, needs Fable review (lane C, KEPT-CODE: English "Send the standby code to everyone first."; the state line under "Old address {ip} still answers and costs money.", above the red "Give it back anyway", after a switch to a sealed standby that every person's file carries; uses «آدرس یدکی» of pub.addons.standby.title and «کد را برای همه بفرستید» of pub.addons.standby.key.title)

## Wave 10

- pub.fail.relay_starting «رله شاید هنوز دارد روشن می‌شود. یک دقیقهٔ دیگر دوباره امتحان کنید.» (client-shared/i18n/d2-extra.fa.json): draft, needs Fable review (lane E, MGMT-LATE-AFTER-BOOT R33: English "The relay may still be starting. Try again in a minute."; the red line when a relay call fails because the relay answers people but its management service is not up yet, e.g. right after a power-on. Hedged on purpose; follows «سرور دارد روشن می‌شود» of pub.health.server.starting and «چند دقیقهٔ دیگر دوباره امتحان کنید» of auto.rest.wait)
- pub.relays.kept.wait.everyone «اول فایل همگانی را عوض کنید.» (client-shared/i18n/d2-extra.fa.json): draft, needs Fable review (lane E, KEPT-LINE-VS-READY: English "Replace the file for everyone first."; the state line of the old address kept after a standby switch, when every person's file follows and the file for everyone is the one reason left; uses «فایل همگانی» and «عوض» of pub.fb.everyone_replaced, beside pub.relays.kept.wait.code)

## Wave 11

- pub.danger.rotate_tls.unchanged «پوشش عوض نشد.» (client-shared/i18n/d2-extra.fa.json): draft, needs Fable review (lane E, E2: English "The disguise was not changed."; the red line in the "Change the disguise" sheet when the helper proved no request reached the relay, above "Daal could not reach the relay."; follows «آدرس عوض نشد.» of pub.rotate.undone and «پوشش شاید عوض شده باشد.» of pub.danger.rotate_tls.failed)
- pub.relays.kept.wait.everyone_made «فایل همگانی آدرس جدید را دارد.» (client-shared/i18n/d2-extra.fa.json): draft, needs Fable review (lane E, E3: English "The file for everyone has the new address."; the state line of the old address kept after a standby switch when nobody is on the list and the file for everyone was already replaced on the address in use, above "Give it back anyway"; «فایل همگانی» of pub.everyone.row, «آدرس جدید» of pub.relays.kept.still_needed)

## Wave 12

- pub.recipients.add.bad_address «این آدرس درست نیست. دوباره نگاهش کنید.» (client-shared/i18n/d2-extra.fa.json): new value, draft, needs Fable review (lane B, B1: English "This address is not right. Check it."; the line under the address field of "Add a person" when the pasted Daal address does not decode (a character dropped, added or changed). Was «این شبیه آدرس daal1… نیست.», which is false for a dropped character)
- measure.grade.no_answer «دفعهٔ قبل اینجا جوابی نیامد» (client-shared/i18n/d2-extra.fa.json): draft, needs Fable review (lane B, B2: English "No answer here last time"; a way's grey grade line on Home and the Files tab when it was tried on this network in a pass where nothing answered and never worked here; not a failure. Same shape as «دفعهٔ قبل اینجا کار نکرد» of measure.grade.failing, beside «هنوز اینجا امتحان نشده» of measure.grade.unknown)
- pub.health.changing «تغییری در حال انجام است. بعد از آن دوباره بررسی کنید.» (client-shared/i18n/d2-extra.fa.json): draft, needs Fable review (lane B, B3: English "A change is running. Check again after it."; the relay health card's line when a change to the relay (address, standby switch, rebuild) ran through the check, instead of a verdict; «بررسی» of pub.health.check_now)

## Field test

Wave 13, field-test report system (specs/field-test-v1.md §10.4). Every
value below is a stand-in draft and needs Fable review. Tester strings
live in client-ui/src/i18n/fa.json (L6); publisher strings in
client-shared/i18n/d2-extra.fa.json, mirrored into client-ui/src/i18n/d2/
(L8). «تست» follows «تست شبکه» of the glossary; «ناشر» is the glossary's
publisher.

Tester (seen only on a phone the publisher marked as a test phone):

- ft.marker «حالت تست تا {date}» (client-ui/src/i18n/fa.json): draft, needs Fable review (English "Test mode until {date}"; a small badge on Home's top line and in the Status header; {date} is a Persian-calendar date with Persian digits)
- ft.report «کپی گزارشی که فقط ناشر می‌تواند بخواند» (client-ui/src/i18n/fa.json): draft, needs Fable review (English "Copy a report only the publisher can read"; the Status button and the "Try something else" sheet item in test mode, in place of «کپی گزارش برای کمک گرفتن»; copies sealed text)
- ft.queue «{n} گزارش در صف، آخرین ارسال {time}» (client-ui/src/i18n/fa.json): draft, needs Fable review (English "{n} waiting, last sent {time}"; a line in Status → Details; {time} is a date and hour)
- ft.queue.none «{n} گزارش در صف، هنوز چیزی ارسال نشده» (client-ui/src/i18n/fa.json): draft, needs Fable review (English "{n} waiting, none sent yet"; the same line before any report was delivered)
- ft.nettest.queued «حالت تست هم سعی می‌کند این را برای ناشر بفرستد.» (client-ui/src/i18n/fa.json): draft, needs Fable review (English "Test mode also tries to send this to the publisher."; one line on the network test's result, beside Send; Repair 1 changed it from "Also queued for the publisher", which the screen could not know)

Publisher (client-shared/i18n/d2-extra.fa.json):

- pub.ft.inbox.title «صندوق گزارش‌ها»: draft, needs Fable review (English "Reports inbox"; a row on the Accounts page)
- pub.ft.inbox.account_note «از حساب گوگلی که برای دال ساختید استفاده کنید، نه حساب شخصی.»: draft, needs Fable review (English "Use the Google account made for Daal, not a personal one.")
- pub.ft.inbox.copy_script «کپی اسکریپت»: draft, needs Fable review (English "Copy the script"; button)
- pub.ft.inbox.url «آدرس صندوق»: draft, needs Fable review (English "Inbox address"; field label)
- pub.ft.inbox.paste_hint «آدرس وب‌اپ را اینجا بگذارید»: draft, needs Fable review (English "Paste the web app address"; field hint)
- pub.ft.inbox.connect «وصل کردن»: draft, needs Fable review (English "Connect"; button)
- pub.ft.inbox.connected «صندوق وصل است»: draft, needs Fable review (English "Inbox connected")
- pub.ft.inbox.fetch «گرفتن گزارش‌های تازه»: draft, needs Fable review (English "Get new reports"; button)
- pub.ft.inbox.fetching «در حال گرفتن گزارش‌ها…»: draft, needs Fable review (English "Getting reports…")
- pub.ft.inbox.got «{n} گزارش تازه»: draft, needs Fable review (English "{n} new reports")
- pub.ft.inbox.none «گزارش تازه‌ای نیست.»: draft, needs Fable review (English "No new reports.")
- pub.ft.inbox.unverified «فرستنده تأیید نشده»: draft, needs Fable review (English "Sender not verified"; a badge on every report row)
- pub.ft.inbox.paste «چسباندن گزارش»: draft, needs Fable review (English "Paste a report"; button)
- pub.ft.inbox.err.update_channel «این اسکریپتِ کانال به‌روزرسانی است. صندوق را یک پروژهٔ جدا بسازید.»: draft, needs Fable review (English "This is the update channel's script. Add the inbox as a new project.")
- pub.ft.inbox.err.not_drop «این آدرس مال اسکریپت صندوق نیست.»: draft, needs Fable review (English "This address is not the inbox script.")
- pub.ft.inbox.err.unreachable «به صندوق وصل نشد.»: draft, needs Fable review (English "Could not reach the inbox.")
- pub.ft.inbox.err.drive «اسکریپت نتوانست فایلی ذخیره کند.»: draft, needs Fable review (English "The script could not save a file.")
- pub.ft.err.has_testers «این رله گوشی تست دارد. رلهٔ دیگری انتخاب کنید.»: draft, needs Fable review (English "This relay has test phones. Use another relay."; the Test relay sheet)
- pub.ft.tester.toggle «گوشی تست»: draft, needs Fable review (English "Test phone"; a switch on a person's row)
- pub.ft.tester.until «تست تا {date}»: draft, needs Fable review (English "Test until {date}"; the switch's state line)
- pub.ft.view.tries «تلاش‌ها»: draft, needs Fable review (English "Tries"; report viewer section)
- pub.ft.view.networks «شبکه‌ها»: draft, needs Fable review (English "Networks"; viewer section)
- pub.ft.view.life «برنامه و گوشی»: draft, needs Fable review (English "App and phone"; viewer section)
- pub.ft.view.ladder «به‌روزرسانی‌ها»: draft, needs Fable review (English "Updates"; viewer section)
- pub.ft.view.nettest «تست شبکه»: draft, needs Fable review (English "Network test"; viewer section, the glossary's term)
- pub.ft.view.uploads «ارسال»: draft, needs Fable review (English "Sending"; viewer section)
- pub.ft.view.log «لاگ»: draft, needs Fable review (English "Log"; viewer section)
- pub.ft.view.save_json «ذخیره به‌صورت JSON»: draft, needs Fable review (English "Save as JSON"; viewer button)
- pub.ft.view.copy_json «کپی به‌صورت JSON»: draft, needs Fable review (English "Copy as JSON"; the same button on Android, where a download goes nowhere; copies the report's JSON)
- pub.ft.inbox.copy_manifest «کپی appsscript.json»: draft, needs Fable review (English "Copy appsscript.json"; button beside "Copy the script"; the file name stays Latin)
- pub.ft.tester.ended «تست {date} تمام شد»: draft, needs Fable review (English "Test ended {date}"; the switch's line after the test's date passed)
- pub.ft.tester.off_unfinished «هنوز کامل خاموش نشده.»: draft, needs Fable review (English "Not fully off yet."; the switch's line, with Try again, when the inbox or the update did not take the change)
- pub.ft.tester.err.limit «هر رله حداکثر ۱۶ گوشی تست می‌تواند داشته باشد.»: draft, needs Fable review (English "A relay can have at most 16 test phones.")
- pub.ft.tester.err.no_inbox «اول صندوق گزارش‌ها را وصل کنید.»: draft, needs Fable review (English "Connect the reports inbox first.")
- pub.addons.err.E_GOOGLE_IS_INBOX «این اسکریپتِ صندوق گزارش‌هاست، نه کانال به‌روزرسانی.»: draft, needs Fable review (English "This is the reports inbox's script, not the update channel's."; the update channel's Google card, when the address pasted is the inbox's)

## 2026-12-13 Servers page: ENGLISH STAND-INS, Persian not written (NEEDS-FABLE)

Server visibility (specs/server-visibility-v1.md §7). Every key below has the English
text verbatim as its Persian value: a stand-in, not a translation. `wiz.*` live in
client-ui/src/i18n/fa.json, `pub.*` in client-shared/i18n/d2-extra.fa.json (mirrored
into client-ui/src/i18n/d2/). Keys ending `_desktop` say "this computer".

- wiz.plan.existing.failed «Could not read your servers.»: NEEDS-FABLE (where: PublisherWizard step 2, "Use a server I already own")
- wiz.plan.existing.fresh.line «{relay} is removed. Everyone on it loses the connection.»: NEEDS-FABLE (where: PublisherWizard step 2, "Use a server I already own")
- wiz.pick.here.title «Use {relay}'s server?»: NEEDS-FABLE (where: ServerPickSheet / PublisherWizard step 2 confirms)
- wiz.pick.here.body «{relay} stops. Everyone on it loses the connection.»: NEEDS-FABLE (where: ServerPickSheet / PublisherWizard step 2 confirms)
- wiz.pick.rebuild «Rebuild {relay}»: NEEDS-FABLE (where: ServerPickSheet / PublisherWizard step 2 confirms)
- wiz.pick.rebuild.sub «Keeps its people. They get new files.»: NEEDS-FABLE (where: ServerPickSheet / PublisherWizard step 2 confirms)
- wiz.pick.fresh «Start fresh»: NEEDS-FABLE (where: ServerPickSheet / PublisherWizard step 2 confirms)
- wiz.pick.fresh.sub «{relay} and its people are removed.»: NEEDS-FABLE (where: ServerPickSheet / PublisherWizard step 2 confirms)
- wiz.pick.fresh.extras «{relay} has extra addresses. Remove them first.»: NEEDS-FABLE (where: ServerPickSheet / PublisherWizard step 2 confirms)
- wiz.pick.fresh.unsure «Open {relay} to check this server first.»: NEEDS-FABLE (where: ServerPickSheet / PublisherWizard step 2 confirms)
- wiz.pick.title «Use this server?»: NEEDS-FABLE (where: ServerPickSheet / PublisherWizard step 2 confirms)
- wiz.pick.wipe «Everything on it is deleted.»: NEEDS-FABLE (where: ServerPickSheet / PublisherWizard step 2 confirms)
- wiz.pick.use «Use it»: NEEDS-FABLE (where: ServerPickSheet / PublisherWizard step 2 confirms)
- pub.servers.title «Servers»: NEEDS-FABLE (where: ServersPage)
- pub.servers.total «{money}/month»: NEEDS-FABLE (where: ServersPage)
- pub.servers.total_partial «At least {money}/month»: NEEDS-FABLE (where: ServersPage)
- pub.servers.loading «Reading your servers…»: NEEDS-FABLE (where: ServersPage)
- pub.servers.no_key «No hosting account connected.»: NEEDS-FABLE (where: ServersPage)
- pub.servers.empty «No servers on this account.»: NEEDS-FABLE (where: ServersPage)
- pub.servers.partial «Some servers could not be read.»: NEEDS-FABLE (where: ServersPage)
- pub.servers.err «Could not read {provider}.»: NEEDS-FABLE (where: ServersPage)
- pub.servers.cannot_list «Daal cannot list {provider} servers yet.»: NEEDS-FABLE (where: ServersPage)
- pub.servers.too_old «Update Daal to see every server.»: NEEDS-FABLE (where: ServersPage)
- pub.servers.place.here «{relay} on this phone»: NEEDS-FABLE (where: ServersPage)
- pub.servers.place.here_desktop «{relay} on this computer»: NEEDS-FABLE (where: ServersPage)
- pub.servers.place.setup «Unfinished setup on this phone»: NEEDS-FABLE (where: ServersPage)
- pub.servers.place.setup_desktop «Unfinished setup on this computer»: NEEDS-FABLE (where: ServersPage)
- pub.servers.place.this_setup «From this setup»: NEEDS-FABLE (where: ServersPage)
- pub.servers.place.here_spare «Left from {relay}'s setup»: NEEDS-FABLE (where: ServersPage)
- pub.servers.place.spare «Second server for {relay}»: NEEDS-FABLE (where: ServersPage)
- pub.servers.place.elsewhere «Made by Daal, not on this phone»: NEEDS-FABLE (where: ServersPage)
- pub.servers.place.elsewhere_desktop «Made by Daal, not on this computer»: NEEDS-FABLE (where: ServersPage)
- pub.servers.place.not_daal «Not made by Daal»: NEEDS-FABLE (where: ServersPage)
- pub.servers.place.unknown «Not on this phone»: NEEDS-FABLE (where: ServersPage)
- pub.servers.place.unknown_desktop «Not on this computer»: NEEDS-FABLE (where: ServersPage)
- pub.servers.place.deleting «Being deleted»: NEEDS-FABLE (where: ServersPage)
- pub.servers.since «{location} · since {date}»: NEEDS-FABLE (where: ServersPage)
- pub.servers.price_unknown «Price unknown»: NEEDS-FABLE (where: ServersPage)
- pub.servers.protected «Protected»: NEEDS-FABLE (where: ServersPage)
- pub.servers.leftovers «Other things that cost money»: NEEDS-FABLE (where: ServersPage)
- pub.servers.clean «Clean up»: NEEDS-FABLE (where: ServersPage)
- pub.servers.not_counted «Backups, snapshots and traffic are not counted.»: NEEDS-FABLE (where: ServersPage)
- pub.servers.one_project «A Hetzner key sees one project only.»: NEEDS-FABLE (where: ServersPage)
- pub.servers.leftover.console «Remove it in the {provider} console.»: NEEDS-FABLE (where: ServersPage)
- pub.account.kind.volume «Disk»: NEEDS-FABLE (where: ServersPage leftovers)
- pub.servers.warn.elsewhere «It may run a relay elsewhere. Its people lose the connection.»: NEEDS-FABLE (where: ServersPage delete confirm and PublisherWizard pick confirm)
- pub.servers.warn.not_daal «Daal did not make it. Everything on it is erased.»: NEEDS-FABLE (where: ServersPage delete confirm and PublisherWizard pick confirm)
- pub.servers.delete «Delete»: NEEDS-FABLE (where: ServersPage)
- pub.servers.delete.title «Delete {name}?»: NEEDS-FABLE (where: ServersPage)
- pub.servers.delete.cost «Stops {money}/month. This cannot be undone.»: NEEDS-FABLE (where: ServersPage)
- pub.servers.delete.final «This cannot be undone.»: NEEDS-FABLE (where: ServersPage)
- pub.servers.delete.go «Delete server»: NEEDS-FABLE (where: ServersPage)
- pub.servers.result.deleted «Deleted.»: NEEDS-FABLE (where: ServersPage)
- pub.servers.result.ip_left «Its address still costs money.»: NEEDS-FABLE (where: ServersPage)
- pub.servers.result.gone «Already gone.»: NEEDS-FABLE (where: ServersPage)
- pub.servers.result.changed «This server changed. Check again.»: NEEDS-FABLE (where: ServersPage)
- pub.servers.result.claimed «A relay on this phone uses it now.»: NEEDS-FABLE (where: ServersPage)
- pub.servers.result.claimed_desktop «A relay on this computer uses it now.»: NEEDS-FABLE (where: ServersPage)
- pub.servers.result.protected «Delete protection is on.»: NEEDS-FABLE (where: ServersPage)
- pub.servers.result.busy «A change is running. Try again in a minute.»: NEEDS-FABLE (where: ServersPage)
- pub.servers.result.failed «Not deleted. It still costs money.»: NEEDS-FABLE (where: ServersPage)
- pub.servers.reminder «{n} servers not on this phone»: NEEDS-FABLE (where: RelayListPage, Accounts card reminder line)
- pub.servers.reminder_one «1 server not on this phone»: NEEDS-FABLE (where: RelayListPage, Accounts card reminder line)
- pub.servers.reminder_desktop «{n} servers not on this computer»: NEEDS-FABLE (where: RelayListPage, Accounts card reminder line)
- pub.servers.reminder_one_desktop «1 server not on this computer»: NEEDS-FABLE (where: RelayListPage, Accounts card reminder line)
- pub.danger.rebuild.same.title «Same place»: NEEDS-FABLE (where: RelayRebuild, "Same place" choice)
- pub.danger.rebuild.same.action «Rebuild»: NEEDS-FABLE (where: RelayRebuild, "Same place" choice)
- pub.danger.rebuild.same.sub «New address. Same people.»: NEEDS-FABLE (where: RelayRebuild, "Same place" choice)
- pub.relays.destroy.server_reused «Another relay now uses this server. Daal kept it.»: NEEDS-FABLE (where: RelayDestroySheet result)
- pub.fail.server_reused «Another relay now uses this server.»: NEEDS-FABLE (where: failureText (red failure line))
- pub.fail.server_in_use «Another relay on this phone uses this server.»: NEEDS-FABLE (where: failureText (red failure line))
- pub.fail.server_in_use_desktop «Another relay on this computer uses this server.»: NEEDS-FABLE (where: failureText (red failure line))
