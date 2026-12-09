// The wrapped standby code (specs/update-ladder-v2.md §3) on screen: the
// publisher's code sheet says a wrapped code is useless without the
// person's own file, so it may go by SMS, a call or a messenger; a plain
// code keeps the earlier wording. The recipient's code field says a code
// works only with the file they already have, and sends either form to
// the engine unchanged.
import {
  afterEach,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vitest";
import { all, byAttr } from "../../test/miniDom";
import type { FakeNode } from "../../test/miniDom";
import { createRig } from "../../test/rig";
import type { Rig } from "../../test/rig";
import type { AddonRow } from "./addonTypes";
import type { AccountsState } from "./accounts";

type Handler = (args: Record<string, unknown> | undefined) => unknown;
let handlers: Record<string, Handler> = {};

vi.mock("@tauri-apps/api/core", () => ({
  invoke: async (cmd: string, args?: Record<string, unknown>) => {
    const h = handlers[cmd];
    if (!h) throw `E_NOT_BUILT: ${cmd} is not mocked`;
    return h(args);
  },
}));
vi.mock("@tauri-apps/api/event", () => ({
  listen: () => Promise.resolve(() => {}),
}));

let rig: Rig;
beforeAll(() => {
  rig = createRig();
  const kept = new Map<string, string>();
  Object.defineProperty(globalThis, "localStorage", {
    configurable: true,
    value: {
      getItem: (k: string) => kept.get(k) ?? null,
      setItem: (k: string, v: string) => void kept.set(k, String(v)),
      removeItem: (k: string) => void kept.delete(k),
    },
  });
});
let ledger: AddonRow[] = [];
beforeEach(() => {
  handlers = { wizard_addons_list: () => ledger };
  ledger = [];
});
afterEach(async () => {
  await rig.unmountAll();
});

const { translate } = await import("../../lib/i18n");
const { AddonsSection } = await import("./AddonsSection");
const { StandbyCodeEntry } = await import("../../components/StandbyCodeEntry");
const en = (k: string) => translate("en", k);
const fa = (k: string) => translate("fa", k);
const tid = (root: FakeNode, id: string) => byAttr(root, "data-testid", id);
const btn = (root: FakeNode, id: string) => byAttr(root, "data-button", id);

const NONE: AccountsState = {
  hetzner: true,
  hetznerAccount: true,
  cloudflare: { connected: false, zone: "" },
  google: { connected: false, scriptMade: false, signIn: false },
};
const PLAIN = "000G40 R40M3 0E209 185WP 03H2G";
const WRAPPED = "DW08XN Z6SE1 KJD95 57SAY MT9M8";

function row(state: AddonRow["state"]): AddonRow {
  return {
    id: 7,
    operator_id: 1,
    kind: "standby",
    state,
    provider_ids: {},
    monthly_cost_cents: 300,
    cost_currency: "EUR",
    has_secret: false,
    detail: { mode: "sealed" },
    created_at_unix: 1,
    updated_at_unix: 1,
  };
}

/** The sheet's form (CALM-TEXT 2: on the sheet itself), and its one
 *  line under the code: only a wrapped code has one. */
const sheetNote = (m: { container: FakeNode }) => tid(m.container, "standby-code-sheet") as FakeNode | null;
/** Whether a node sits inside a closed fold (a <details>). */
const inFold = (n: FakeNode | null) => {
  for (let up = n?.parentNode ?? null; up; up = up.parentNode) if (up.nodeName === "DETAILS") return true;
  return false;
};
const formLine = (m: { container: FakeNode }) =>
  all(sheetNote(m) as FakeNode, (n) => n.nodeName === "P" && n.getAttribute("data-form") != null)[0] ?? null;

describe("the publisher sees which code it is sending", () => {
  it("a wrapped code: one line says it is useless without the person’s file", async () => {
    ledger = [row("ready")];
    handlers.wizard_addon_standby_key = () => ({
      key: WRAPPED,
      form: "wrapped",
    });
    const m = await rig.mount(
      <AddonsSection t={en} operatorId={1} accounts={NONE} />,
    );
    await rig.click(btn(m.container, "standby-show-key"));
    expect(tid(m.container, "standby-key")?.textContent).toBe(WRAPPED);
    expect(sheetNote(m)?.getAttribute("data-form")).toBe("wrapped");
    expect(formLine(m)?.textContent).toBe(en("standby.wrap.body"));
    expect(en("standby.wrap.body")).toMatch(/SMS/);
  });

  it("beside a wrapped code, one quiet action shows the plain code with its caution", async () => {
    ledger = [row("ready")];
    handlers.wizard_addon_standby_key = () => ({
      key: WRAPPED,
      form: "wrapped",
      plain_key: PLAIN,
    });
    const m = await rig.mount(
      <AddonsSection t={en} operatorId={1} accounts={NONE} />,
    );
    await rig.click(btn(m.container, "standby-show-key"));
    const fallback = btn(m.container, "standby-key-plain");
    expect(fallback?.textContent).toContain(en("standby.wrap.fallback"));
    await rig.click(fallback);
    expect(tid(m.container, "standby-key")?.textContent).toBe(PLAIN);
    // A plain code: the title is the whole step, no line under the code.
    expect(sheetNote(m)?.getAttribute("data-form")).toBe("plain");
    expect(formLine(m)).toBeNull();
    expect(btn(m.container, "standby-key-plain")).toBeNull();
  });

  it("a plain code (an Everyone file, or an older app): the earlier wording", async () => {
    ledger = [row("ready")];
    handlers.wizard_addon_standby_key = () => ({ key: PLAIN });
    const m = await rig.mount(
      <AddonsSection t={en} operatorId={1} accounts={NONE} />,
    );
    await rig.click(btn(m.container, "standby-show-key"));
    expect(sheetNote(m)?.getAttribute("data-form")).toBe("plain");
    expect(formLine(m)).toBeNull();
    expect(m.container.textContent).not.toContain(en("standby.wrap.body"));
    // The title is the step (floor 7).
    expect(m.container.textContent).toContain(en("pub.addons.standby.key.title"));
  });

  it("a switch shows the form the helper sent", async () => {
    ledger = [row("ready")];
    handlers.wizard_addon_standby_promote = () => ({
      addon: row("promoted"),
      key: WRAPPED,
      key_form: "wrapped",
      refresh_note_published: true,
      warnings: [],
    });
    const m = await rig.mount(
      <AddonsSection t={en} operatorId={1} accounts={NONE} />,
    );
    await rig.click(btn(m.container, "standby-switch"));
    ledger = [row("promoted")];
    await rig.click(btn(m.container, "confirm-yes"));
    expect(tid(m.container, "standby-key")?.textContent).toBe(WRAPPED);
    expect(sheetNote(m)?.getAttribute("data-form")).toBe("wrapped");
  });

  it("a switch that could not tell apps says so on the code sheet (S-17)", async () => {
    // The confirm no longer promises that apps are told.
    expect(en("pub.addons.standby.switch.body")).not.toMatch(/People's apps are told, and/);
    ledger = [row("ready")];
    handlers.wizard_addon_standby_promote = () => ({
      addon: row("promoted"),
      key: WRAPPED,
      key_form: "wrapped",
      refresh_note_published: false,
      warnings: ["the refresh note could not be published: no_pack_url"],
    });
    const m = await rig.mount(
      <AddonsSection t={en} operatorId={1} accounts={NONE} />,
    );
    await rig.click(btn(m.container, "standby-switch"));
    ledger = [row("promoted")];
    await rig.click(btn(m.container, "confirm-yes"));
    const told = tid(m.container, "standby-not-told");
    expect(told?.textContent).toContain(en("pub.addons.standby.switch.not_told"));
    expect(tid(m.container, "standby-warnings")?.textContent).toContain("no_pack_url");
  });

  it("a switch that told apps adds nothing", async () => {
    ledger = [row("ready")];
    handlers.wizard_addon_standby_promote = () => ({
      addon: row("promoted"),
      key: WRAPPED,
      key_form: "wrapped",
      refresh_note_published: true,
      warnings: [],
    });
    const m = await rig.mount(
      <AddonsSection t={en} operatorId={1} accounts={NONE} />,
    );
    await rig.click(btn(m.container, "standby-switch"));
    await rig.click(btn(m.container, "confirm-yes"));
    expect(tid(m.container, "standby-not-told")).toBeNull();
  });
});

describe("the code sheet reads note_outcome (M3, REV2-10)", () => {
  // A switch on a relay whose files hold `mirrors` refresh addresses,
  // answered with this note outcome. The answer itself says whether the
  // files named refresh addresses (S3); `mirrors` null: it does not say
  // (an older app). Nothing is read before the switch.
  async function switchWith(
    answer: Record<string, unknown>,
    mirrors: number | null,
    t = en,
  ) {
    ledger = [row("ready")];
    handlers.wizard_freshness_status = () => {
      throw "the switch must not read the status first";
    };
    handlers.wizard_addon_standby_promote = () => ({
      addon: row("promoted"),
      key: PLAIN,
      warnings: [],
      ...(mirrors == null ? {} : { prior_pack_had_refresh_addresses: mirrors > 0 }),
      ...answer,
    });
    const m = await rig.mount(
      <AddonsSection t={t} operatorId={1} accounts={NONE} />,
    );
    await rig.click(btn(m.container, "standby-switch"));
    ledger = [row("promoted")];
    await rig.click(btn(m.container, "confirm-yes"));
    expect(tid(m.container, "standby-key")?.textContent).toBe(PLAIN);
    return tid(m.container, "standby-not-told");
  }

  it("no refresh address, note written: nothing added", async () => {
    expect(await switchWith({ refresh_note_published: true, note_outcome: "written" }, 0)).toBeNull();
  });

  it("no refresh address, note not_signed: not told, although the switch signed a pack", async () => {
    const told = await switchWith({ refresh_note_published: true, note_outcome: "not_signed", note_reason: "network" }, 0);
    expect(told?.getAttribute("data-told")).toBe("no");
    expect(told?.textContent).toContain(en("pub.addons.standby.switch.not_told"));
    // Known: in view, never in the fold (floor 3).
    expect(inFold(told)).toBe(false);
  });

  it("no refresh address, not_written after both writes: not told (STANDBY-SECOND-WRITE)", async () => {
    // The wizard now folds the second write into the outcome: a write
    // that may have gone out reads `unconfirmed`, so not_written is no.
    const told = await switchWith({ refresh_note_published: true, note_outcome: "not_written", note_reason: "rate_limited" }, 0);
    expect(told?.getAttribute("data-told")).toBe("no");
    expect(told?.textContent).toContain(en("pub.addons.standby.switch.not_told"));
  });

  it("no refresh address, the GitHub write unconfirmed: may not have been told", async () => {
    const told = await switchWith({ refresh_note_published: true, note_outcome: "unconfirmed", note_reason: "network" }, 0);
    expect(told?.getAttribute("data-told")).toBe("maybe");
    expect(told?.textContent).toContain(en("pub.addons.standby.switch.maybe_not_told"));
    expect(told?.textContent).not.toContain(en("pub.addons.standby.switch.not_told"));
    // A guess: under the sheet's one Details (CALM-TEXT 2).
    expect(inFold(told)).toBe(true);
  });

  it("no refresh address and no GitHub switch: nothing could tell anyone", async () => {
    const told = await switchWith({ refresh_note_published: true, note_outcome: "" }, 0);
    expect(told?.getAttribute("data-told")).toBe("no");
  });

  it("refresh addresses took it: never 'not told', whatever the note did", async () => {
    for (const outcome of ["", "written", "unconfirmed", "not_written", "not_signed"]) {
      expect(await switchWith({ refresh_note_published: true, note_outcome: outcome }, 2)).toBeNull();
      await rig.unmountAll();
    }
  });

  it("refresh addresses that did not take it: not told, as before", async () => {
    const told = await switchWith({ refresh_note_published: false, note_outcome: "written" }, 2);
    expect(told?.getAttribute("data-told")).toBe("no");
  });

  it("an older app with no note_outcome keeps the earlier rule", async () => {
    expect(await switchWith({ refresh_note_published: true }, 0)).toBeNull();
    await rig.unmountAll();
    const told = await switchWith({ refresh_note_published: false }, 0);
    expect(told?.getAttribute("data-told")).toBe("no");
  });

  it("the refresh addresses cannot be read, or a word this build does not know: never silent unless written (R5)", async () => {
    for (const outcome of ["not_written", "not_signed", "unconfirmed", ""]) {
      const told = await switchWith({ refresh_note_published: true, note_outcome: outcome }, null);
      expect(told?.getAttribute("data-told"), outcome).toBe("maybe");
      await rig.unmountAll();
    }
    expect(await switchWith({ refresh_note_published: true, note_outcome: "written" }, null)).toBeNull();
    await rig.unmountAll();
    expect((await switchWith({ refresh_note_published: false, note_outcome: "not_written" }, null))?.getAttribute("data-told")).toBe("no");
    await rig.unmountAll();
    expect((await switchWith({ refresh_note_published: true, note_outcome: "a_new_outcome" }, 0))?.getAttribute("data-told")).toBe("maybe");
    await rig.unmountAll();
    const told = await switchWith({ refresh_note_published: false, note_outcome: "a_new_outcome" }, 0);
    expect(told?.getAttribute("data-told")).toBe("no");
  });

  it("people were told, but the wizard warned: the warning is still shown (R6)", async () => {
    const warn = "refresh_note_problem: 1 of 2 refresh addresses took the pack";
    const told = await switchWith({ refresh_note_published: false, note_outcome: "written", warnings: [warn] }, 0);
    expect(told).toBeNull();
    const body = rig.win.document.body as unknown as Parameters<typeof tid>[0];
    expect(tid(body, "standby-warnings")?.textContent).toContain(warn);
  });

  it("the new line has English and Persian", () => {
    const k = "pub.addons.standby.switch.maybe_not_told";
    expect(en(k)).not.toBe(k);
    expect(en(k)).not.toContain("—");
    expect(fa(k)).not.toBe(en(k));
  });
});

describe("the recipient types either form", () => {
  it("no extra line under the help (CALM-TEXT); the code goes to the engine as typed", async () => {
    const typed: string[] = [];
    const m = await rig.mount(
      <StandbyCodeEntry
        t={en}
        enter={async (k) => {
          typed.push(k);
          return "accepted";
        }}
      />,
    );
    expect(tid(m.container, "standby-code-file-note")).toBeNull();
    await rig.type(
      btn(m.container, "standby-code-input"),
      "dw08xn-z6se1 kjd95 57say mt9m8",
    );
    await rig.click(btn(m.container, "standby-code-go"));
    expect(typed).toEqual([WRAPPED]);
  });

  it("both lines exist in Persian, without narrated gestures", () => {
    for (const k of ["standby.wrap.body", "standby.wrap.fallback"]) {
      expect(fa(k)).not.toBe(k);
      expect(fa(k)).not.toBe(en(k));
      expect(fa(k)).not.toContain("بزنید");
    }
  });
});
