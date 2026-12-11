# UI touch-ups seen on the Samsung (2026-11-22)

Copied from `build/ux/notes/touchups.md` (not tracked) so the list lives
in the tree. Wave 7 (lane L4) checked each item against the code and its
tests on 2026-12-11. Every item is done in code; none has been looked at
on a phone since, which is the one thing left (TOUCH-1).

- [x] **Accounts summary line:** "Connected: Hetzner · Cloudflare" left
  out Google. Done 2026-12-04 (wave 1, lane 1D): the line names Hetzner,
  Cloudflare, Google and GitHub, each when connected
  (`RelayListPage.tsx` `connectedAccountNames`).
- [x] **Wizard header:** the page title, the step dots and a second large
  step title were three layers of heading. Now the page title is the only
  heading; the step name is one small label beside the dots
  (`PublisherWizard.tsx` `StepStrip`, `data-testid="wizard-step-label"`;
  `redesign.test.tsx`, `wizardAccounts.test.tsx`).
- [x] **Cloudflare "Make the key" link:** Origin Rules arrived unticked.
  The permission key is `origin`, not `origin_rules`
  (`addons/AccountSheets.tsx` `cloudflareTokenUrl`; `addonCards.test.tsx`).
  Which boxes arrive ticked was not re-checked on Cloudflare's page.
- [x] **Relay build wait:** a Cancel that rolls back
  (`data-button="build-cancel"`) and a live line "Try {n} of {max} · {time}"
  (`data-testid="build-wait"`, `buildLog.ts` `healthWait`).
- [x] **Details panel** (kept looking like a terminal):
  - each line once (`buildLog.ts` `appendEvent`, by the shell's `seq`);
  - a time stamp on each line (`lineTime`);
  - the health wait is one live line with the try, the box and this
    device's address (`visibleLines`, `healthWait`);
  - the firewall window names the address it was opened for;
  - the SSH observer lines say "(optional log viewer)".
  Tests: `buildLog.test.ts`.

Left: look at all of the above on a phone (the Samsung or the Sony).
