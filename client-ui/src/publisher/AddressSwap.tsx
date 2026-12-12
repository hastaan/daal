// AddressSwap — Wave 3 Step 9, the rotation ladder's L3 rung, given a
// screen for the first time.
//
// WHY IT HAD NONE UNTIL NOW
//
// L3 replaces the internet address a relay answers on by re-pointing a
// reserved ("floating") IP. It is the rung that attacks the failure
// mode that actually kills a relay — an address-level block — and it is
// the only rung that finishes in seconds instead of minutes, because
// nothing is rebuilt.
//
// It was unreachable from the UI, and the reason is instructive: the
// command needed `new_floating_ip_id`, a numeric id issued by the cloud
// provider, and no screen ever asked for one. A publisher could not
// have guessed it.
//
// THE FIRST VERSION OF THIS FILE THEN RE-CREATED THE PROBLEM, and it is
// worth writing down because the mistake is subtle and it disabled the
// whole wave. It gated the rung on `currentFloatingIpId !== ''` and
// pre-filled the field with that same id. Both halves were wrong for
// the same reason: before Step 9 nothing in the repo could MINT a
// floating IP, so no relay in the field has one, so the gate disabled
// L3 on 100% of relays — and on the few where it did open, the default
// action was to re-attach the address the relay was already on, which
// completes, reports a successful rotation, writes a history row and
// publishes a freshness document while the relay stays on the burned
// address. The whole point of Step 9 is that an empty id now means
// "reserve one for this relay", so availability is a property of the
// PROVIDER ADAPTER (`can_reserve_address`), not of what happens to be
// attached today, and the field starts empty.
//
// THE THING THE OPERATOR MUST BE TOLD, AND THE REASON THIS FILE EXISTS
//
// Swapping the address invalidates nothing about anyone's keys, and the
// server keeps running — but every file already handed out names the
// OLD address. What happens next depends entirely on whether those
// files carry refresh addresses:
//
//   * they do  → the apps find the new address themselves. Not
//     instantly, and NOT while someone's tunnel is up: Daal refuses to
//     fetch new settings through the tunnel it is trying to repair
//     (Wave 1's fail-closed rule), so a recipient who is still
//     connected on the old address follows only once that connection
//     drops. Saying "instant" here would be a lie with a support
//     ticket attached.
//   * they do not → nothing tells them. Every file dies at the moment
//     the swap completes and each one has to be rebuilt and delivered
//     by hand.
//
// The confirm sheet branches on `mirrorsInPack`, which comes from the
// SIGNED PACK and not from what the publisher has configured — see
// FreshnessPanel's header for why those are different questions.
//
// A THIRD CASE (lead decision L6, wave 1 closing round): no refresh
// address, but "Updates through GitHub" is on and its last note carries
// a real update. Then the people whose file was made after the switch
// went on find the new address by themselves the next time their app
// looks; everyone else needs a new file. The screen says so only when
// the gittag row proves it (noteCover.ts); when it cannot tell it keeps
// the no-self-heal sentence.
//
// The facts are read ONCE, when the sheet opens, and the result sheet
// uses that same copy (review S-2): the parent re-reads `mirrorsInPack`
// after the move, from the pack the move has just signed, and adding a
// refresh address signs nothing, so the live value can say "the files
// carry refresh addresses" about files made before them. After the move
// the result follows what the wizard says happened (`note_outcome`,
// the warning codes), never the absence of a warning.
//
// One exception to "the copy from when the sheet opened" (review REV2-2):
// "people find the new address by themselves" also needs the pack the
// move has just signed to name refresh addresses. A refresh address
// removed since the last signing leaves the new pack with none, nothing
// goes to the old ones, and the files people hold learn nothing. So the
// self-heal result needs both the copy from before AND the count read
// again after the move; until that read answers the line stays empty.

import { useState } from "react";
import { Addons, Wizard, classifyPublisherError } from "./wizardCommands";
import type { RotateExecuteOutput } from "./wizardCommands";
import type { AddonRow } from "./addons/addonTypes";
import {
  ListRow,
  Button,
  Sheet,
  Input,
  Disclosure,
} from "../design/primitives";
import {
  coverAfter,
  gittagRow,
  noteCover,
  notePeopleCount,
  noteSwitchOn,
} from "./noteCover";
import type { NoteCover } from "./noteCover";
import type { Locale } from "../lib/i18n";
import { num } from "./ui";
import { isolate } from "../lib/format";
import {
  ID_CODES as ID_WARNING_CODES,
  mirrorsFellShort,
  rotationWarningLines,
} from "./rotationWarnings";
import {
  failureKey,
  failureParts,
  rawErrorText,
  retryCannotFix,
  rotationFailureKeys,
} from "./failureText";
import type { FailureParts } from "./failureText";

interface Props {
  t: (k: string) => string;
  operatorId: number;
  relayLabel: string;
  /** Provider-side id of the floating IP already attached, or "" when
   *  the relay has none. Read from the operator record — never typed
   *  by a human, never invented.
   *
   *  Used to SHOW which address the relay is on and to refuse a
   *  re-attach of it. NOT an availability gate: see `canReserve`. */
  currentFloatingIpId: string;
  /** Whether this relay's provider adapter can reserve an address on
   *  its own. When true, leaving the field empty is a valid answer
   *  and the rung is available on a relay that has never had an
   *  address — which is every relay provisioned before this wave. */
  canReserve: boolean;
  /** W3-11: the last health check read whether the relay can bind an
   *  address. `false`: it cannot (too old), the button is off with the
   *  reason. `null`/absent: not known, the button stays on (the press
   *  is safe: the helper probes the relay first). */
  canBindAddress?: boolean | null;
  /** How many refresh addresses are inside the pack recipients hold.
   *  Zero means this swap ends in hand-delivery. */
  mirrorsInPack: number;
  /** How many people are holding a file from this relay. */
  liveRecipients: number;
  /** The relay has a file for everyone. GitHub notes never reach it. */
  everyoneFile?: boolean;
  /** The only refresh address is the Google channel: the pack travels
   *  inside it, so there is no download address to fill. */
  googleOnly?: boolean;
  /** The reader's language, for the digits of a count. */
  locale?: Locale;
  /** The clock, for tests (unix seconds). */
  now?: () => number;
  disabled?: boolean;
  /** The page's shared mgmt-call wrapper — the SAME one every other
   *  box-touching action uses.
   *
   *  This sheet used to call `Wizard.rotateExecute` directly and
   *  render `String(e)`, which was harmless while L3 was a pure
   *  cloud-API rung. It is not one any more: since the guest-OS half
   *  landed, an L3 opens an ephemeral firewall window for this
   *  device's public IP and makes a signed call to the relay, so it
   *  now fails in the two ways every other mgmt action fails —
   *  E_HELPER_IP_MISSING / E_HELPER_IP_STALE (the operator's address
   *  changed; re-detect and retry, which this wrapper offers) and
   *  E_RELAY_TOO_OLD (the relay's pinned mgmt binary cannot bind an
   *  address; not retryable, and the answer EVERY relay in the field
   *  gives until the box artifact is re-released). Both need the
   *  page's classification and translated copy rather than a raw
   *  developer sentence in front of a Farsi-speaking operator.
   *
   *  Returns true when the call succeeded. */
  runMgmt: (
    fn: () => Promise<void>,
    setErr: (s: string | null) => void,
    /** Gets the untouched error: a rotation that stands although it
     *  failed (E_ROTATION_NOT_RECORDED) still changed the relay. */
    onRaw?: (e: unknown) => void,
    /** `autoRetry: false`: never run again by itself (REBUILD-AUTO-RETRY). */
    opts?: { autoRetry?: boolean },
  ) => Promise<boolean>;
  /** Called after a successful swap so the parent can re-read the
   *  relay (the address it displays has just changed). */
  onDone: () => void;
}

const BODY: React.CSSProperties = {
  fontSize: 13,
  color: "var(--fg)",
  lineHeight: 1.55,
};
const LABEL: React.CSSProperties = { fontSize: 12, color: "var(--muted)" };

export function AddressSwap({
  t,
  operatorId,
  relayLabel,
  currentFloatingIpId,
  canReserve,
  canBindAddress = null,
  mirrorsInPack,
  liveRecipients,
  everyoneFile = false,
  googleOnly = false,
  locale = "en",
  now = () => Math.floor(Date.now() / 1000),
  runMgmt,
  disabled,
  onDone,
}: Props) {
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  // The untouched error of the last failed press, split for the sheet,
  // and whether that press sent an empty address id (Daal could have
  // rented one). Noted at the press: the field under Details can be
  // edited after the failure.
  const [errRaw, setErrRaw] = useState<{ e: unknown; emptyId: boolean } | null>(
    null,
  );
  // The move failed but stands (E_ROTATION_NOT_RECORDED). The sheet
  // then shows only what happened: its question and its button belong
  // to a move that is already made, and a second press would reserve
  // one more address and move people off the one just taken.
  const [stands, setStands] = useState(false);
  const [done, setDone] = useState<RotateExecuteOutput | null>(null);
  // What the sheet was decided from, read when it opens (S-2).
  const [facts, setFacts] = useState<Facts | null>(null);
  // The gittag row read again after the move, for the counts.
  const [rowAfter, setRowAfter] = useState<AddonRow | null>(null);
  // Refresh addresses in the pack the move has just signed (REV2-2):
  // null until read, 'failed' when the read failed.
  const [mirrorsAfter, setMirrorsAfter] = useState<number | "failed" | null>(
    null,
  );
  // Starts EMPTY, never pre-filled with the current id. A pre-filled
  // field makes "press the confirm button" mean "re-attach the
  // address you are already on", which is a no-op the system used to
  // report as a successful rotation.
  const [fipId, setFipId] = useState("");
  const [reason, setReason] = useState("");

  // Available when the adapter can mint an address, or when one is
  // already attached and can be swapped for another. Gating on the
  // attached id alone disabled the rung on every relay in the field.
  const tooOld = canBindAddress === false;
  const available = (canReserve || currentFloatingIpId !== "") && !tooOld;
  // Re-attaching the same address changes nothing a censor can see.
  // The wizard refuses it and the CLI's post-condition would catch it
  // anyway; saying so before the press is cheaper than either.
  const isNoOp = fipId.trim() !== "" && fipId.trim() === currentFloatingIpId;
  // An empty field is a valid answer only where the adapter can
  // reserve. Elsewhere the operator has to supply an id they reserved
  // in the provider console.
  const canSubmit = !isNoOp && (canReserve || fipId.trim() !== "");

  const openSheet = () => {
    setErr(null);
    setErrRaw(null);
    setStands(false);
    const snap: Facts = {
      mirrors: mirrorsInPack,
      googleOnly,
      everyoneFile,
      row: null,
      read: false,
    };
    setFacts(snap);
    setOpen(true);
    // A shell without the ledger, or a failed read: "cannot tell",
    // which keeps the no-self-heal sentence.
    Addons.list(operatorId)
      .then((rows) =>
        setFacts((f) =>
          f === snap
            ? {
                ...snap,
                row: gittagRow(Array.isArray(rows) ? rows : []),
                read: true,
              }
            : f,
        ),
      )
      .catch(() => setFacts((f) => (f === snap ? { ...snap, read: true } : f)));
  };

  const run = async () => {
    setBusy(true);
    setErrRaw(null);
    // Boxed because runMgmt's callback returns void; a bare `let`
    // assigned inside it narrows to null for the compiler.
    const out: { v: RotateExecuteOutput | null } = { v: null };
    const sentId = fipId.trim();
    const ok = await runMgmt(
      async () => {
        out.v = await Wizard.rotateExecute(
          operatorId,
          "L3",
          reason.trim() || "address blocked",
          // Empty means "reserve one" — the self-service path.
          // Sending an empty string rather than omitting it keeps
          // the boundary explicit; the Rust side trims either way.
          { newFloatingIpId: sentId },
        );
      },
      setErr,
      (e) => {
        setErrRaw({ e, emptyId: sentId === "" });
        // The move failed but stands: the relay's address did change,
        // so the page re-reads it. The sheet stays open with the
        // explanation.
        if (classifyPublisherError(e) === "E_ROTATION_NOT_RECORDED") {
          setStands(true);
          onDone();
        }
      },
      // An address move rents an address: never run twice by itself.
      { autoRetry: false },
    );
    setBusy(false);
    if (ok && out.v) {
      setRowAfter(null);
      setMirrorsAfter(null);
      setDone(out.v);
      setOpen(false);
      onDone();
      // The counts may have moved with the write (people_behind is
      // filled on every write). Best effort: the copy read before
      // the move stands in when this fails.
      Addons.list(operatorId)
        .then((rows) => setRowAfter(gittagRow(Array.isArray(rows) ? rows : [])))
        .catch(() => {});
      Wizard.freshnessStatus(operatorId)
        .then((f) =>
          setMirrorsAfter(
            Array.isArray(f?.mirrors_in_pack) ? f.mirrors_in_pack.length : 0,
          ),
        )
        .catch(() => setMirrorsAfter("failed"));
    }
  };

  // After a failed read, the parent's own value (it re-reads on onDone
  // and falls back to 0 itself).
  const mirrorsNow = mirrorsAfter === "failed" ? mirrorsInPack : mirrorsAfter;

  const confirmCase = facts ? consequenceBefore(facts, now()) : null;
  const firstMove = currentFloatingIpId === "";

  // A failed press: the lines to show, the lines for Details, the raw
  // text (CALM-TEXT). `err` (set by runMgmt) says whether there is one.
  const failure =
    err !== null && errRaw ? sheetFailure(t, errRaw.e, errRaw.emptyId) : null;
  const failKeys = errRaw ? rotationFailureKeys(rawErrorText(errRaw.e)) : [];
  // The address id: needed on the sheet where Daal cannot rent one,
  // optional (under Details) where it can.
  const fipField = (
    <Input
      value={fipId}
      data-button="address-fip"
      onChange={(e) => {
        setFipId(e.target.value);
        // A refusal about the id typed is about that id: once the field
        // changes it no longer applies (walk 2026-12-12: the red line
        // stayed after the field was cleared).
        if (errRaw && fieldFailure(errRaw.e)) {
          setErr(null);
          setErrRaw(null);
        }
      }}
      style={{ fontFamily: "var(--font-mono)" }}
    />
  );
  const fipSame = isNoOp ? (
    <div style={{ color: "var(--red)", fontSize: 12 }}>
      {t("pub.danger.address.field.fip_same")}
    </div>
  ) : null;
  // A move that stands is a result: its title says what happened,
  // unless it did not finish (then its own title, "Change not finished").
  const standsTitle =
    stands && failKeys[0]?.key !== "pub.rotate.not_recorded.unfinished";
  // A failed press that does not stand: nothing moved (every failure
  // after the new address lands is undone or stands, commands.rs
  // `rotate_execute`), so the title says it and the red line that said
  // the same goes (CALM-TEXT OE2-03).
  const failedTitle = err !== null && !stands;
  // Nothing moved and the cause is one a second press cannot fix (a
  // locked Daal, a changed key, a missing key, an old helper): the
  // button that rents again goes, and with it the cost line
  // (ADDR-UNDONE-BUTTON, CT-R4, floor 1).
  const noRetry = failedTitle && retryCannotFix(failKeys);
  const failLines = failure
    ? failedTitle
      ? failure.lines.filter((l) => l !== t("pub.rotate.undone"))
      : failure.lines
    : [];
  // The cost line goes only where the failure's own lines say the money
  // at stake (L11, PV-10).
  const failMoney = !!errRaw && failureSaysMoney(errRaw.e, errRaw.emptyId);
  const people = confirmPeople(
    confirmCase,
    firstMove,
    facts?.everyoneFile ?? everyoneFile,
    liveRecipients,
    facts?.googleOnly ?? googleOnly,
  );
  const result = done
    ? doneParagraph(
        t,
        facts,
        done,
        rowAfter,
        mirrorsNow,
        now(),
        liveRecipients,
        locale,
      )
    : null;

  return (
    <>
      <ListRow
        title={t("pub.danger.address.title")}
        subtitle={
          available
            ? t("pub.danger.address.body")
            : tooOld
              ? t("pub.danger.address.unavailable.too_old")
              : t("pub.danger.address.unavailable")
        }
        // One layout for the drawer's rows (CALM-TEXT OE-03 f): the
        // one-word button at the end of the title's line.
        stack={false}
        wrapSubtitle
        trailing={
          <Button
            variant="danger"
            leading="refresh"
            aria-label={t("pub.danger.address.title")}
            onClick={(e) => {
              e.stopPropagation();
              openSheet();
            }}
            // Not hidden when unavailable: a rung the
            // operator cannot see is a rung they will never
            // learn exists. It is shown, disabled, with the
            // subtitle saying so.
            disabled={disabled || busy || !available}
            dataButton="address-change"
          >
            {t("pub.danger.address.action")}
          </Button>
        }
      />

      {open && (
        <Sheet
          title={
            standsTitle
              ? t("pub.danger.address.done.title")
              : failedTitle
                ? t("pub.danger.address.failed.title")
                : stands
                  ? // Did not finish: a result, not the
                    // confirm question (lead ruling B).
                    t("pub.danger.address.unfinished.title")
                  : t("pub.danger.address.confirm.title").replace(
                      "{relay}",
                      relayLabel,
                    )
          }
          onClose={() => {
            if (!busy) setOpen(false);
          }}
          width={560}
          footer={
            <span style={{ display: "inline-flex", gap: 8 }}>
              <Button
                variant="ghost"
                onClick={() => setOpen(false)}
                disabled={busy}
                dataButton="address-change-cancel"
              >
                {stands || noRetry ? t("common.close") : t("common.cancel")}
              </Button>
              {!noRetry && (
                <Button
                  variant="danger"
                  onClick={() => void run()}
                  disabled={stands || busy || !canSubmit || !facts?.read}
                  dataButton="address-change-go"
                >
                  {busy
                    ? t("pub.danger.address.working")
                    : t("pub.danger.address.confirm.action")}
                </Button>
              )}
            </span>
          }
        >
          <div style={{ display: "grid", gap: 10 }}>
            {!stands && (
              <>
                {/* Who loses what, as one paragraph: the
                                    whole point of the sheet, and it
                                    branches on the signed pack. Not under
                                    the failed title (failedTitle): nothing
                                    moved, so the count and the download-
                                    address line read as a contradiction
                                    there (lead ruling B). */}
                {!failedTitle && (
                  <ConfirmConsequence
                    t={t}
                    c={confirmCase}
                    people={people}
                    locale={locale}
                  />
                )}

                {/* Pressing the button with the field empty
                                    rents an address (floor 2). Not repeated
                                    after a failure whose lines already say
                                    the money at stake (L11, PV-10). */}
                {costLineShown({
                  canReserve,
                  fipId,
                  failMoney,
                  noRetry,
                }) && (
                  <div style={BODY} data-testid="address-cost">
                    {t("pub.danger.address.confirm.cost")}
                  </div>
                )}

                {/* The move cannot run without an id where
                                    Daal cannot rent one: the field stays. */}
                {!canReserve && (
                  <>
                    <label style={LABEL}>
                      {t("pub.danger.address.field.fip")}
                    </label>
                    {fipField}
                    {fipSame}
                  </>
                )}
              </>
            )}

            {failLines.length > 0 && (
              <div
                data-testid="address-error"
                style={{
                  // A move that stands is a result: its
                  // lines in the ordinary colour.
                  color: standsTitle ? "var(--fg)" : "var(--red)",
                  fontSize: 12,
                  whiteSpace: "pre-line",
                  lineHeight: 1.5,
                  unicodeBidi: "plaintext",
                  textAlign: "start",
                }}
              >
                {failLines.join("\n")}
              </div>
            )}
            {err !== null && !failure && (
              <div
                data-testid="address-error"
                style={{
                  color: "var(--red)",
                  fontSize: 12,
                  whiteSpace: "pre-line",
                }}
              >
                {err}
              </div>
            )}
            {/* Why the button is off, outside the fold: a closed
                            fold unmounts it (CR-8). Draws nothing unless
                            the id is the current one. */}
            {canReserve && !stands && fipSame}

            <Disclosure summary={t("ui.details")} dataButton="address-details">
              <div style={{ display: "grid", gap: 8 }}>
                {!stands && (
                  <>
                    <div style={MUTED}>
                      {firstMove
                        ? t("pub.danger.address.confirm.old_ip_primary")
                        : t("pub.danger.address.confirm.old_ip")}
                    </div>
                    {/* Explains the count line: not where it is not drawn. */}
                    {people.who && !failedTitle && (
                      <div style={MUTED}>
                        {t("pub.danger.address.note_who")}
                      </div>
                    )}
                    {canReserve ? (
                      <>
                        <label style={LABEL}>
                          {t("pub.danger.address.field.fip")}
                        </label>
                        {fipField}
                        <div style={MUTED}>
                          {t("pub.danger.address.field.fip_help")}
                        </div>
                      </>
                    ) : (
                      <div style={MUTED}>
                        {t("pub.danger.address.field.fip_help_manual")}
                      </div>
                    )}
                    <label style={LABEL}>
                      {t("pub.danger.address.field.reason")}
                    </label>
                    <Input
                      value={reason}
                      onChange={(e) => setReason(e.target.value)}
                    />
                  </>
                )}
                {failure?.fold.map((l, i) => (
                  <div
                    key={`f${i}`}
                    style={MUTED}
                    data-testid="address-error-more"
                  >
                    {l}
                  </div>
                ))}
                {failure?.raw && <RawText text={failure.raw} />}
              </div>
            </Disclosure>
          </div>
        </Sheet>
      )}

      {done && result && (
        <Sheet
          title={t("pub.danger.address.done.title")}
          onClose={() => setDone(null)}
          width={520}
          footer={
            // No "New files for everyone" here (RR-01): the
            // move keeps the relay's keys, so that flow
            // answers "already done" and hands out the files
            // made before the move, with the old address.
            // The step line in the sheet says what to do.
            <Button
              onClick={() => setDone(null)}
              dataButton="address-change-close"
            >
              {t("common.close")}
            </Button>
          }
        >
          <DoneSheet t={t} done={done} p={result} />
        </Sheet>
      )}
    </>
  );
}

const MUTED: React.CSSProperties = { ...BODY, color: "var(--muted)" };

/** The wizard's own words, under Details: left to right, as they came. */
function RawText({ text }: { text: string }) {
  return (
    <div
      dir="ltr"
      data-raw="true"
      style={{
        ...MUTED,
        fontSize: 12,
        whiteSpace: "pre-line",
        textAlign: "start",
        overflowWrap: "anywhere",
      }}
    >
      {text}
    </div>
  );
}

/**
 * A failed press, split for this sheet (CALM-TEXT L2, design 2 §2.2).
 * The two rotation codes say what stands themselves. A failure whose
 * sentence would be the general one ("Something went wrong.", "Daal could
 * not reach the relay.") gets the sheet's own lines instead: the address
 * was not changed, and, only when the press sent no address id (Daal
 * could have rented one), that a new address may still cost money. Every
 * other coded refusal keeps its one line.
 *
 * "Not changed" holds for an uncoded or unreachable failure (PV-15):
 * `rotate_execute` (commands.rs) arms its unwind the moment the helper
 * hands back the moved record, and from there every failure comes back
 * as E_ADDRESS_MOVE_UNDONE or E_ROTATION_NOT_RECORDED. An error without
 * those codes failed before or inside the helper, which writes no record
 * on failure and gives back an address it rented (daal-deploy
 * `assign-fip`); one it could not give back is the money line.
 */
export function sheetFailure(
  t: (k: string) => string,
  e: unknown,
  emptyId: boolean,
): FailureParts {
  const p = failureParts(t, e);
  const code = classifyPublisherError(e);
  if (code === "E_ADDRESS_MOVE_UNDONE" || code === "E_ROTATION_NOT_RECORDED")
    return p;
  // The wizard refused the id of the address the relay is on, before
  // anything was rented: the field's own line, not "not changed".
  if (SAME_ADDRESS_REFUSAL.test(rawErrorText(e)))
    return {
      lines: [t("pub.danger.address.field.fip_same")],
      fold: [],
      raw: p.raw,
    };
  const key = failureKey(e);
  if (key !== "pub.fail.generic" && key !== "pub.fail.unreachable") return p;
  return {
    lines: [
      t("pub.rotate.undone"),
      ...(emptyId ? [t("pub.rotate.undone.check")] : []),
    ],
    // "Daal could not reach the relay." is a cause worth keeping: under
    // Details, above the raw text. The general sentence says nothing.
    fold: key === "pub.fail.unreachable" ? [t(key), ...p.fold] : p.fold,
    raw: p.raw,
  };
}

/** The wizard's refusal of the id the relay is already on (commands.rs
 *  `rotate_execute`, uncoded). */
const SAME_ADDRESS_REFUSAL = /this relay is already on floating IP/i;

/** A refusal about the address id typed: it stops applying once the
 *  field changes. */
export function fieldFailure(e: unknown): boolean {
  return (
    classifyPublisherError(e) === "E_ADDRESS_IS_KEPT" ||
    classifyPublisherError(e) === "E_ADDRESS_IS_STANDBY" ||
    SAME_ADDRESS_REFUSAL.test(rawErrorText(e))
  );
}

/** "A new address costs money every month." only where the press rents
 *  one: Daal can rent and the id field is empty (walk 2026-12-12: not
 *  with an id typed). That holds on a failure sheet too: its button is
 *  the retry, and with the field empty a retry rents (review C-safety-7,
 *  floor 2, PV-10). Not where the button is gone (noRetry), nor where
 *  the failure's own lines already say the money (failMoney). */
export function costLineShown(o: {
  canReserve: boolean;
  fipId: string;
  failMoney: boolean;
  noRetry: boolean;
}): boolean {
  return o.canReserve && o.fipId.trim() === "" && !o.failMoney && !o.noRetry;
}

/** Whether the lines of a failed press already say the money at stake:
 *  a new address that may still cost money, or one that does (L11,
 *  PV-10). Then the confirm's cost line is not repeated above them. */
export function failureSaysMoney(e: unknown, emptyId: boolean): boolean {
  const code = classifyPublisherError(e);
  if (code === "E_ADDRESS_MOVE_UNDONE" || code === "E_ROTATION_NOT_RECORDED") {
    return rotationFailureKeys(rawErrorText(e)).some(
      (l) =>
        !l.fold &&
        (l.key === "pub.rotate.undone.check" ||
          l.key === "pub.rotate.undone.leaked"),
    );
  }
  const key = failureKey(e);
  return (
    emptyId && (key === "pub.fail.generic" || key === "pub.fail.unreachable")
  );
}

/** What the sheet was decided from, read once when it opened. */
interface Facts {
  mirrors: number;
  googleOnly: boolean;
  everyoneFile: boolean;
  /** The gittag row, or null (none, or not read). */
  row: AddonRow | null;
  /** The row read has answered (or failed). */
  read: boolean;
}

/** The consequence for people holding a file, before the move. */
export type Consequence =
  { k: "self_heal" } | { k: "note"; cover: NoteCover } | { k: "no_self_heal" };

export function consequenceBefore(
  f: Pick<Facts, "mirrors" | "row">,
  nowUnix: number,
): Consequence {
  if (f.mirrors > 0) return { k: "self_heal" };
  const cover = noteCover(f.row, nowUnix);
  return cover ? { k: "note", cover } : { k: "no_self_heal" };
}

/** The consequence after the move, from what the wizard says happened. */
export type Outcome =
  | { k: "reading" }
  | { k: "self_heal" }
  | { k: "self_heal_short" }
  | { k: "note_written"; cover: NoteCover }
  | { k: "note_pending" }
  | { k: "no_self_heal" };

export function consequenceAfter(
  f: Pick<Facts, "mirrors" | "row"> | null,
  done: Pick<RotateExecuteOutput, "note_outcome" | "warning_codes">,
  rowAfter: AddonRow | null,
  nowUnix: number,
  /** Refresh addresses in the pack the move signed, read after it;
   *  null while that read has not answered. */
  mirrorsNow: number | null = null,
): Outcome {
  const mirrors = f?.mirrors ?? 0;
  if (mirrors > 0) {
    if (mirrorsNow === null) return { k: "reading" };
    // The files people hold name refresh addresses, and so does the
    // new pack (REV2-2: a pack left with none sends nothing to them).
    if (mirrorsNow > 0) {
      // "A fresh note has been published" only when no refresh
      // address fell short (S-8: PUB-1 keeps a move with 0 or 1 of 2).
      return mirrorsFellShort(done)
        ? { k: "self_heal_short" }
        : { k: "self_heal" };
    }
  }
  const row = f?.row ?? null;
  const outcome = String(done.note_outcome ?? "");
  // The wizard's own word about this move's note comes first (REV2-8,
  // shapes.md §3): it says 'written' only when a switch was on, also when
  // the row could not be read when the sheet opened.
  if (outcome === "written") {
    // The note now carries the new pack; who can read it is what the
    // row says (B7), read again after the write when possible.
    const before = noteCover(row, nowUnix) ?? coverFromRow(row);
    return { k: "note_written", cover: coverAfter(before, rowAfter) ?? before };
  }
  if (!noteSwitchOn(row)) return { k: "no_self_heal" };
  // The switch was on and the note does not (surely) carry the new pack:
  // only when it was covering people before is there anything to say
  // beyond the no-self-heal sentence.
  if (
    outcome === "unconfirmed" ||
    outcome === "not_written" ||
    outcome === "not_signed"
  ) {
    return noteCover(row, nowUnix)
      ? { k: "note_pending" }
      : { k: "no_self_heal" };
  }
  return { k: "no_self_heal" };
}

/** The counts of a row whose last note was not (yet) a real one. */
function coverFromRow(row: AddonRow | null): NoteCover {
  // No row: the counts are unknown, so never "everyone" (shapes.md §3).
  if (!row?.detail) return { behind: 0, before: 0, everyone: false };
  const d = row.detail as { people_behind?: number; people_before?: number };
  const behind = Math.max(0, Math.floor(Number(d.people_behind ?? 0)));
  const before = Math.max(0, Math.floor(Number(d.people_before ?? 0)));
  return { behind, before, everyone: behind === 0 && before === 0 };
}

/** The people paragraph of the confirm sheet (CALM-TEXT design 2):
 *  sentence 1 says who is cut off or needs a file, sentence 2 the file
 *  for everyone. `count` marks sentence 1 as the count line. */
export interface ConfirmPeople {
  first: string | null;
  count: boolean;
  n: number;
  everyone: boolean;
  /** "People with an older file need a new one." goes under Details. */
  who: boolean;
}

export function confirmPeople(
  c: Consequence | null,
  firstMove: boolean,
  everyoneFile: boolean,
  liveRecipients: number,
  googleOnly = false,
): ConfirmPeople {
  // Until the row read answers, the safe sentence.
  const k = c?.k ?? "no_self_heal";
  if (k === "self_heal") {
    // Apps update by themselves through Google alone; through any other
    // update address only once the relay's new file is at the download
    // address, which the result then asks for. The disguise sheet's
    // line for that state, one key for both (PV-14).
    const first = googleOnly
      ? "pub.danger.address.confirm.self_heal"
      : "pub.danger.rotate_tls.confirm.body_fresh";
    return { first, count: false, n: 0, everyone: false, who: false };
  }
  if (c && c.k === "note") {
    if (c.cover.everyone) {
      // With a file for everyone, that file is the only thing to say.
      return everyoneFile
        ? { first: null, count: false, n: 0, everyone: true, who: false }
        : {
            first: "pub.danger.address.confirm.note_heal_all",
            count: false,
            n: 0,
            everyone: false,
            who: false,
          };
    }
    // Nobody on the relay: the zero line, as the no-update case says
    // it (DA2-2). A row from an older build can still carry counts.
    if (liveRecipients <= 0) {
      return {
        first: "pub.danger.address.confirm.count_none",
        count: false,
        n: 0,
        everyone: everyoneFile,
        who: false,
      };
    }
    // The number from the row's two counts (DA-1, L10): exact where
    // they allow it, else the ceiling ("Up to {n}"). Never too low.
    const p = notePeopleCount(c.cover, liveRecipients) ?? {
      n: liveRecipients,
      exact: false,
    };
    if (!firstMove) {
      // "may lose" is true for an exact number and a ceiling alike.
      const key =
        p.n === 1
          ? "pub.danger.address.confirm.no_self_heal.one"
          : "pub.danger.address.confirm.no_self_heal";
      return {
        first: key,
        count: true,
        n: p.n,
        everyone: everyoneFile,
        who: true,
      };
    }
    if (p.exact || p.n === 1) {
      const key =
        p.n === 1
          ? "pub.danger.address.note_behind.one"
          : "pub.danger.address.note_behind";
      return {
        first: key,
        count: true,
        n: p.n,
        everyone: everyoneFile,
        who: true,
      };
    }
    return {
      first: "pub.danger.address.confirm.note_heal",
      count: false,
      n: p.n,
      everyone: everyoneFile,
      who: true,
    };
  }
  if (liveRecipients <= 0)
    return {
      first: "pub.danger.address.confirm.count_none",
      count: false,
      n: 0,
      everyone: everyoneFile,
      who: false,
    };
  // A first move leaves the old address answering: the files do not stop
  // working, they just never learn the new one (S-8).
  const base = firstMove
    ? "pub.danger.address.note_behind"
    : "pub.danger.address.confirm.no_self_heal";
  return {
    first: liveRecipients === 1 ? `${base}.one` : base,
    count: true,
    n: liveRecipients,
    everyone: everyoneFile,
    who: false,
  };
}

function countText(
  t: (k: string) => string,
  key: string,
  n: number,
  locale: Locale,
): string {
  return t(key).replace("{n}", num(locale, n));
}

function ConfirmConsequence({
  t,
  c,
  people,
  locale,
}: {
  t: (k: string) => string;
  c: Consequence | null;
  people: ConfirmPeople;
  locale: Locale;
}) {
  const k = c?.k ?? "no_self_heal";
  const first = people.first
    ? countText(t, people.first, people.n, locale)
    : null;
  return (
    // One colour for the paragraph: amber when it opens with the count.
    <div
      data-testid="address-consequence"
      data-case={k}
      style={people.count && first ? { ...BODY, color: "var(--amber)" } : BODY}
    >
      {first &&
        (people.count ? (
          <span data-testid="address-note-behind">{first}</span>
        ) : (
          first
        ))}
      {first && people.everyone ? " " : null}
      {people.everyone ? t("pub.danger.address.note_everyone") : null}
    </div>
  );
}

/** The people paragraph of the result sheet: sentence 1, the file for
 *  everyone, whether it asks the person to give files, and whether it
 *  counts people who need one (then the step "Give each person a new
 *  file." stands under it, floor 4). */
export interface DoneParagraph {
  o: Outcome;
  first: string | null;
  count: boolean;
  everyone: boolean;
  asksFiles: boolean;
  asksPeople: boolean;
  who: boolean;
}

export function doneParagraph(
  t: (k: string) => string,
  facts: Facts | null,
  done: RotateExecuteOutput,
  rowAfter: AddonRow | null,
  mirrorsNow: number | null,
  nowUnix: number,
  liveRecipients: number,
  locale: Locale,
): DoneParagraph {
  const o = consequenceAfter(facts, done, rowAfter, nowUnix, mirrorsNow);
  const everyoneFile = !!facts?.everyoneFile;

  // The people paragraph: sentence 1, and the file for everyone.
  let first: string | null = null;
  let count = false;
  let everyone = false;
  // The paragraph asks the person to give files: then the old address
  // matters to them and its line stays in view.
  let asksFiles = false;
  // The people line counts people who need a file ("{n} people…",
  // "Up to {n}…"): the per-person step goes under it (RR-01).
  let asksPeople = false;
  let who = false;
  switch (o.k) {
    case "reading":
      break;
    case "self_heal":
      first = t(
        facts?.googleOnly
          ? "pub.danger.address.done.self_heal_google"
          : "pub.danger.address.done.self_heal",
      );
      break;
    case "self_heal_short":
      first = t("pub.danger.address.done.self_heal_short");
      break;
    case "note_written":
      everyone = everyoneFile;
      if (!o.cover.everyone) {
        // The same number as the confirm sheet (DA-1, L10); with
        // nobody on the relay no people line (as at zero below).
        const p = notePeopleCount(o.cover, liveRecipients);
        if (p) {
          if (p.exact || p.n === 1) {
            first = countText(
              t,
              p.n === 1
                ? "pub.danger.address.note_behind.one"
                : "pub.danger.address.note_behind",
              p.n,
              locale,
            );
            count = true;
          } else {
            first = countText(
              t,
              "pub.danger.address.done.note_heal",
              p.n,
              locale,
            );
          }
          asksFiles = true;
          asksPeople = true;
          who = true;
        }
      } else if (!everyoneFile) {
        first = t("pub.danger.address.done.note_heal_all");
      }
      break;
    case "note_pending":
      first = t("pub.danger.address.done.note_pending");
      break;
    default:
      everyone = everyoneFile;
      if (liveRecipients > 0) {
        first = countText(
          t,
          liveRecipients === 1
            ? "pub.danger.address.note_behind.one"
            : "pub.danger.address.note_behind",
          liveRecipients,
          locale,
        );
        count = true;
        asksFiles = true;
        asksPeople = true;
      }
  }
  if (everyone) asksFiles = true;
  return { o, first, count, everyone, asksFiles, asksPeople, who };
}

/** The result sheet (CALM-TEXT design 3): the people paragraph, the old
 *  address where it asks something of the person, the warnings that do,
 *  and one Details for the rest. */
function DoneSheet({
  t,
  done,
  p,
}: {
  t: (k: string) => string;
  done: RotateExecuteOutput;
  p: DoneParagraph;
}) {
  const { o, first, count, everyone, asksFiles, asksPeople, who } = p;

  // The old address. Kept by Daal: it still costs money (floor 7).
  // The server's own: a fact that asks nothing, under Details.
  const held = done.prior_address_kept
    ? t("pub.danger.address.done.body_held").replace(
        "{ip}",
        isolate(done.prior_address_kept),
      )
    : null;
  const own =
    !held && done.prior_address_still_serves
      ? t("pub.danger.address.done.body_kept").replace(
          "{ip}",
          isolate(done.prior_address_still_serves),
        )
      : null;
  const gone = !held && !own ? t("pub.danger.address.done.body") : null;
  const goneVisible = !!gone && asksFiles;

  // The warnings: an address that still costs money and a next step
  // stay in view; the rest goes under Details.
  const lines = rotationWarningLines(t, done);
  const shown: { code: string; text?: string; next?: string }[] = [];
  const folded: { code: string; text: string }[] = [];
  const raws: string[] = [];
  let retry = false;
  lines.forEach((l, i) => {
    if (l.raw) {
      raws.push(l.text);
      return;
    }
    let text: string | undefined;
    if (ID_WARNING_CODES.has(l.code)) {
      // Already on the sheet as the held line (DA-4).
      if (l.code === "prior_address_not_released" && done.prior_address_kept) {
        const w = done.warnings?.[i];
        if (w) raws.push(w);
      } else {
        text = l.text;
      }
    } else if (!(l.code === "mirrors_short" && o.k === "self_heal_short")) {
      folded.push({ code: l.code, text: l.text });
    }
    let next: string | undefined;
    if (l.nextKey === "pub.rotate.next.retry") retry = true;
    else next = l.next;
    if (text || next) shown.push({ code: l.code, text, next });
  });
  // Daal retrying is said in view only when nothing else is.
  const retryVisible =
    retry && !first && !everyone && !held && !goneVisible && shown.length === 0;

  const foldAny =
    !!own ||
    !!held ||
    (!!gone && !goneVisible) ||
    who ||
    folded.length > 0 ||
    (retry && !retryVisible) ||
    raws.length > 0;

  return (
    <div style={{ display: "grid", gap: 10 }}>
      <div
        data-testid="address-outcome"
        data-case={o.k}
        style={count && first ? { ...BODY, color: "var(--amber)" } : BODY}
      >
        {first &&
          (count ? (
            <span data-testid="address-note-behind">{first}</span>
          ) : (
            first
          ))}
        {first && everyone ? " " : null}
        {everyone ? t("pub.danger.address.note_everyone") : null}
      </div>
      {/* The next step for the people counted above (floor 4):
                each person's 'Give a new file' makes a file with the
                new address. */}
      {asksPeople && first && (
        <div style={BODY} data-testid="address-done-step">
          {t("pub.danger.rotate_tls.done.step")}
        </div>
      )}
      {held && (
        <div style={BODY} data-testid="address-done-first">
          {held}
        </div>
      )}
      {goneVisible && (
        <div style={BODY} data-testid="address-done-first">
          {gone}
        </div>
      )}
      {(shown.length > 0 || retryVisible) && (
        <div
          data-testid="rotation-warnings"
          style={{ display: "grid", gap: 6 }}
        >
          {shown.map((w, i) => (
            <div
              key={i}
              data-testid="rotation-warning"
              data-code={w.code || undefined}
              style={{ display: "grid", gap: 2 }}
            >
              {w.text && <div style={BODY}>{w.text}</div>}
              {w.next && (
                <div data-testid="rotation-warning-next" style={BODY}>
                  {w.next}
                </div>
              )}
            </div>
          ))}
          {retryVisible && <div style={BODY}>{t("pub.rotate.next.retry")}</div>}
        </div>
      )}
      {foldAny && (
        <Disclosure summary={t("ui.details")} dataButton="address-done-details">
          <div style={{ display: "grid", gap: 8 }}>
            {own && (
              <div style={MUTED} data-testid="address-done-first">
                {own}
              </div>
            )}
            {held && (
              <div style={MUTED}>
                {t("pub.danger.address.done.body_held_more")}
              </div>
            )}
            {gone && !goneVisible && (
              <div style={MUTED} data-testid="address-done-first">
                {gone}
              </div>
            )}
            {who && <div style={MUTED}>{t("pub.danger.address.note_who")}</div>}
            {folded.map((w, i) => (
              <div
                key={`w${i}`}
                style={MUTED}
                data-testid="rotation-warning-more"
                data-code={w.code || undefined}
              >
                {w.text}
              </div>
            ))}
            {retry && !retryVisible && (
              <div style={MUTED}>{t("pub.rotate.next.retry")}</div>
            )}
            {raws.map((r, i) => (
              <RawText key={`r${i}`} text={r} />
            ))}
          </div>
        </Disclosure>
      )}
    </div>
  );
}
