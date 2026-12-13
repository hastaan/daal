# Persian still to check on a real phone

Persian is now written and reviewed on Opus (owner, 2026-12-13); it no
longer waits for Fable. Every draft this file used to list, the Servers
page included, has its reviewed value in the catalogs, and no key is an
English stand-in any more. What is left below only a native read on a
real phone can settle: Android's or Samsung's own Persian labels that
Daal quotes, and wording the code builds around a catalog value.

Source of truth: client-shared/i18n/*.json (mirrored into
client-ui/src/i18n/d2 by tools/sync-i18n.mjs). client-ui/src/test/needsFable.ts
reads this file: a line of the form `- key «English»: NEEDS-FABLE` would
exempt that key from the "Persian is not still English" checks. There are
none now; do not add one without the owner's say.

## Labels Daal quotes from the phone's own Persian

- docs/pilot/recipient-fa.md, «تنظیم باتری», the Samsung line: the Persian names for Unrestricted, Background usage limits, Never sleeping apps, Sleeping apps and Deep sleeping apps. They are Samsung One UI's own menu labels and nothing in the repo shows them, so they can only be confirmed on a Samsung phone set to Persian (phone-checklist, "The battery setting", step 5). A guess would send family members looking for a menu that does not exist.
- home.always_on.more: the quoted Android labels «VPN همیشه روشن» and «مسدود کردن اتصال‌های بدون VPN». They are AOSP's Persian as far as anyone here knows, but Samsung One UI may word them differently. Check them on a Persian-language phone before the family sees them. The same check covers home.always_on.line («دال همیشه روشن بماند؟»), which leans on «همیشه روشن» as the setting's name.

## Wording the code builds

- ft.queue / ft.queue.none (Status → Details, test mode only): queueText in client-ui/src/lib/fieldTest.ts joins the hour window with «–», where a native writer would put «تا», and it fills {n}=0 into the sentence, which then reads «۰ گزارش در صف». A native app says «گزارشی در صف نیست», which needs a separate zero-count key. The colon added to ft.queue fixes only the double comma.
