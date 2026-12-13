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
