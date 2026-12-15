// PeopleSection — who has access, and each person's own file.
//
// One row per person (spec C7.2 §4): their initial, their name, one
// badge, ONE send button and a ⋯. The four ways a file can leave the
// phone (an app, a QR code, text, a saved file) are in the send sheet
// the button and the row open, not five buttons on every row (H-14).
// "Give a new file" and "Remove access" are in the person's ⋯.
//
// One primary action for the section: "Add". It is gold only while
// nobody is on the list; after that the send buttons carry the weight.
// The section's own ⋯ (beside "Add") holds "New files for everyone"
// when the page offers it (refile/refile.ts), and the calm card the page
// shows right after a removal sits under the header (`notice`).
//
// Field test (specs/field-test-v1.md §1.4, §10.3): once the reports
// inbox is connected, each person on a relay that is not the Test relay
// has a "Test phone" switch, with "Test until <date>" while on; turning
// it on marks their file "Needs a new file" (the new file carries their
// test slot). Without an inbox, or on the Test relay: nothing.
// Turned off while the inbox did not take the revoke, or the refresh
// note did not reach its places: "Not fully off yet." and Try again
// (which turns it off again). A test whose date has passed: "Test ended
// <date>" under the switch (off). On a relay with no update place
// (Updates through Google or GitHub), one line under the first test
// phone says it needs one, with «Turn on» (FT walk 2026-12-14, finding a).

import { useCallback, useEffect, useState } from 'react';
import type { ReactNode } from 'react';
import { Wizard } from './wizardCommands';
import type { ArtifactInfo, InboxStatus, RecipientSummary, Tester, TesterSet } from './wizardCommands';
import {
    Avatar,
    Badge,
    Button,
    Card,
    Disclosure,
    Icon,
    IconButton,
    ListRow,
    OverflowMenu,
    Toggle,
    useToast,
} from '../design/primitives';
import { formatDate } from '../lib/format';
import { untilDay } from '../lib/fieldTest';
import { inboxFailureKey } from './fieldTestView';
import { explainFailure } from './failureText';
import type { MenuItem } from '../design/primitives';
import type { ActionState } from './useAction';
import { num, useLocale } from './ui';

export interface PersonRow {
    /** Stable React key. */
    key: string;
    label: string;
    /** Null only for a file whose roster row is gone. */
    recipient: RecipientSummary | null;
    /** Null when the roster has no file entry for them at all. */
    file: ArtifactInfo | null;
    revoked: boolean;
}

/** What to call a person on screen: the name the owner gave them, else
 *  the relay-side name, else the row number. Never empty — confirms
 *  interpolate it into a sentence that has to name one person. */
export function personLabel(r: RecipientSummary): string {
    return r.display_name || r.name || `#${r.id}`;
}

/** One row per person: the roster joined to its files. People first,
 *  in roster order; a file with no roster row (should not happen, but
 *  the file is still a working credential and must stay reachable)
 *  goes last. */
export function joinPeople(
    recipients: RecipientSummary[],
    files: ArtifactInfo[],
): PersonRow[] {
    const byId = new Map<number, ArtifactInfo>();
    for (const f of files) {
        if (f.kind === 'sbpx' && f.recipient_id != null) byId.set(f.recipient_id, f);
    }
    const seen = new Set<number>();
    const rows: PersonRow[] = recipients.map((r) => {
        seen.add(r.id);
        return {
            key: `p${r.id}`,
            label: personLabel(r),
            recipient: r,
            file: byId.get(r.id) ?? null,
            revoked: r.revoked_at_unix > 0,
        };
    });
    for (const f of files) {
        if (f.kind !== 'sbpx') continue;
        if (f.recipient_id != null && seen.has(f.recipient_id)) continue;
        // Nothing to do with a file that is neither on disk nor on the
        // roster.
        if (!f.exists) continue;
        rows.push({
            key: `f${f.path}`,
            label: f.recipient_label || `#${f.recipient_id ?? '?'}`,
            recipient: null,
            file: f,
            revoked: false,
        });
    }
    return rows;
}

/** Which file a person has on this phone: a new one (another path, time or
 *  size) means the file was made again. */
export function fileStamp(f: ArtifactInfo | null): string {
    return f && f.exists ? `${f.path}|${f.modified_at_unix}|${f.size_bytes}` : '';
}

/** Where a person stands: what their one badge says, and what a tap on
 *  their row does. */
export type PersonState = 'ready' | 'behind' | 'no_file' | 'waiting' | 'removed';

/** `behind` (PERSON-READY-AFTER-CHANGE): their file is on this phone but
 *  names an address or disguise the relay has left, and cannot learn the
 *  new one; the result sheet of that change said they need a new file. */
export function personStateOf(p: PersonRow, waiting = false): PersonState {
    if (p.revoked) return 'removed';
    if (waiting) return 'waiting';
    if (!p.file?.exists) return 'no_file';
    if (p.recipient?.file_behind === true) return 'behind';
    return 'ready';
}

const STATE_BADGE: Record<PersonState, { tone: 'good' | 'warn' | 'neutral'; key: string }> = {
    ready: { tone: 'good', key: 'pub.people.badge.ready' },
    behind: { tone: 'warn', key: 'pub.people.badge.needs_new_file' },
    no_file: { tone: 'warn', key: 'pub.people.badge.no_file' },
    waiting: { tone: 'warn', key: 'pub.people.badge.needs_answer' },
    removed: { tone: 'neutral', key: 'pub.people.badge.removed' },
};

/** The one line about a person, for screen readers and older callers. */
export function personState(t: (k: string) => string, p: PersonRow, waiting = false): string {
    const s = personStateOf(p, waiting);
    if (s === 'removed') return t('pub.people.state.removed');
    if (s === 'waiting') return t('pub.people.state.needs_answer');
    if (s === 'no_file') return t('pub.people.state.no_file');
    if (s === 'behind') return t('pub.people.state.needs_new_file');
    return t('pub.people.state.has_file');
}

/** What the "Test phone" switch needs from the shell. */
export interface TesterApi {
    inboxStatus(): Promise<InboxStatus>;
    isTestRelay(operatorId: number): Promise<boolean>;
    testers(): Promise<Tester[]>;
    set(operatorId: number, recipient: string, on: boolean): Promise<TesterSet>;
}

export const testerApi: TesterApi = {
    inboxStatus: () => Wizard.reportInboxStatus(),
    isTestRelay: (op) => Wizard.testRelayStatus(op).then((s) => s.is_test_relay),
    testers: () => Wizard.fieldTestTesters(),
    set: (op, recipient, on) => Wizard.fieldTestTesterSet(op, recipient, on),
};

interface TesterState {
    /** Shown at all: the inbox is connected and this is not the Test relay. */
    shown: boolean;
    /** By recipient fingerprint: on, until (YYYY-MM-DD). */
    on: Map<string, string>;
    /** Switched here and their file needs replacing: on, it lacks the
     *  new slot; off, it still carries the old one. By fingerprint: the
     *  stamp of the file they had when the switch moved (fileStamp).
     *  Once a new file is made the stamp differs and the overlay stops:
     *  "Needs a new file" must not outlive the new file (FT walk,
     *  2026-12-13). */
    behind: Map<string, string>;
    /** By fingerprint: the test that ended by its date (until). */
    ended: Map<string, string>;
    /** Turned off here, and the revoke or the refresh note did not go:
     *  not fully off (Try again turns it off again). */
    offPending: Set<string>;
    /** By fingerprint: a change sent to the shell and not answered yet,
     *  and where it moves the switch to. The shell waits for the relay
     *  (relay_lock) and then signs and sends, which takes seconds on a
     *  phone: the switch shows where it is going and says so meanwhile,
     *  instead of greying out and dropping a tap. */
    pending: Map<string, boolean>;
}

/** The switch's state for the relay these people are on. Every failure
 *  to read leaves it hidden: test mode never stands in the way. */
function useTesters(people: PersonRow[], api: TesterApi | null) {
    const operatorId = people.find((p) => typeof p.recipient?.operator_id === 'number' && p.recipient.operator_id > 0)?.recipient
        ?.operator_id;
    const [st, setSt] = useState<TesterState>({
        shown: false,
        on: new Map(),
        behind: new Map(),
        ended: new Map(),
        offPending: new Set(),
        pending: new Map(),
    });
    const load = useCallback(async () => {
        if (!api || operatorId === undefined) return;
        try {
            const inbox = await api.inboxStatus();
            if (!inbox.connected || (await api.isTestRelay(operatorId))) {
                setSt((s) => ({ ...s, shown: false }));
                return;
            }
            const list = await api.testers();
            const on = new Map<string, string>();
            const ended = new Map<string, string>();
            // Turned off without finishing, as the shell kept it: still
            // "not fully off" after a reload or a restart.
            const offPending = new Set<string>();
            for (const x of list) {
                if (x.operator_id !== operatorId) continue;
                const fp = x.recipient.toLowerCase();
                if (x.on && !x.ended) on.set(fp, x.until);
                // The latest test of theirs that ended by its date.
                else if (x.ended && (ended.get(fp) ?? '') < x.until) ended.set(fp, x.until);
                if (!x.on && x.off_pending === true) offPending.add(fp);
            }
            for (const fp of on.keys()) {
                ended.delete(fp);
                offPending.delete(fp);
            }
            setSt((s) => ({ ...s, shown: true, on, ended, offPending }));
        } catch {
            setSt((s) => ({ ...s, shown: false }));
        }
    }, [api, operatorId]);
    useEffect(() => {
        void load();
    }, [load]);
    return { st, setSt, operatorId };
}

/** `YYYY-MM-DD` as a day in the reader's language. */
export function dayOf(locale: Parameters<typeof formatDate>[0], ymd: string): string {
    const d = untilDay(ymd);
    return d ? formatDate(locale, d) : ymd;
}

interface Props {
    t: (k: string) => string;
    action: ActionState;
    loading: boolean;
    people: PersonRow[];
    onAdd: () => void;
    /** Open the send sheet for this person (their row, their button). */
    onSend: (p: PersonRow) => void;
    /** Their file is missing on this device: make it again. */
    onRemake: (r: RecipientSummary) => void;
    /** Give them a new file and cancel the old one. `test`: they are a
     *  test phone and the new file is what turns test mode on. */
    onReplace: (r: RecipientSummary, why?: 'test') => void;
    onRemoveAccess: (r: RecipientSummary) => void;
    onRemoveFromList: (r: RecipientSummary) => void;
    /** PB-1: people waiting for an answer after a restore. Their row
     *  says so and offers nothing: the question card is where they are
     *  settled, and a tap on the row goes there. */
    waiting?: ReadonlySet<number>;
    onWaitingTap?: () => void;
    /** PB-2: relay user names the relay lets in that this phone's list
     *  has no row for (added on the other phone after the backup). */
    relayOnly?: string[];
    onRemoveRelayOnly?: (relayUser: string) => void;
    /** The file for everyone, when this relay has one: one more row.
     *  behind: it names an address or disguise the relay has left and
     *  cannot follow (ArtifactInfo.file_behind); the row then shows
     *  "Needs a new file" and its tap and icon replace it (onReplace),
     *  as a person's row does (wave 10 E4). */
    everyone?: { onSend: () => void; onAbout: () => void; behind?: boolean; onReplace?: () => void } | null;
    /** "Links for other apps" for this person (their ⋯ menu). */
    onLinks?: (r: RecipientSummary) => void;
    /** "New files for everyone" (the section's ⋯), when offered. */
    onRefile?: () => void;
    /** A calm card under the header (the offer after a removal). */
    notice?: ReactNode;
    /** The field test's "Test phone" switch (null: never shown). */
    testers?: TesterApi | null;
    /** The relay's update places (Updates through Google or GitHub).
     *  `missing`: none is on, so a held test phone cannot send its report
     *  until the relay is back (FT walk 2026-12-14, finding a): one line
     *  under the first test phone, with a button that turns one on. Null
     *  or absent: not known, nothing shown. */
    updatePlace?: { missing: boolean; onTurnOn: () => void } | null;
}

export function PeopleSection({
    t,
    action,
    loading,
    people,
    onAdd,
    onSend,
    onRemake,
    onReplace,
    onRemoveAccess,
    onRemoveFromList,
    waiting,
    onWaitingTap,
    relayOnly = [],
    onRemoveRelayOnly,
    everyone,
    onLinks,
    onRefile,
    notice,
    testers = testerApi,
    updatePlace = null,
}: Props) {
    const locale = useLocale();
    const toast = useToast();
    const { st, setSt, operatorId } = useTesters(people, testers);
    /** The file a person has on this phone now (fileStamp), by fingerprint. */
    const stampOf = (fp: string) => fileStamp(people.find((p) => p.recipient?.fingerprint_hex?.toLowerCase() === fp)?.file ?? null);
    const flip = async (r: RecipientSummary, on: boolean) => {
        if (!testers || operatorId === undefined) return;
        const fp = r.fingerprint_hex.toLowerCase();
        // One change per person at a time; the switch already shows the
        // one under way, so a second tap is not lost in silence.
        if (st.pending.has(fp)) return;
        setSt((s) => ({ ...s, pending: new Map(s.pending).set(fp, on) }));
        const done = (m: Map<string, boolean>) => {
            const out = new Map(m);
            out.delete(fp);
            return out;
        };
        try {
            const res = await testers.set(operatorId, r.fingerprint_hex, on);
            // Off, and the inbox did not take the revoke or the new pack
            // did not reach its refresh places: the phone may still send.
            const unfinished = !res.on && (!res.revoke_sent || (res.refresh_note_problem ?? '') !== '');
            setSt((s) => {
                const m = new Map(s.on);
                const behind = new Map(s.behind);
                const offPending = new Set(s.offPending);
                const ended = new Map(s.ended);
                if (res.on) {
                    m.set(fp, res.until);
                    ended.delete(fp);
                    offPending.delete(fp);
                    if (res.needs_new_file) behind.set(fp, stampOf(fp));
                } else {
                    m.delete(fp);
                    // Off: the file here still carries the slot (the old
                    // gate and member), so it is not handed out again
                    // (finding j).
                    if (res.needs_new_file) behind.set(fp, stampOf(fp));
                    else behind.delete(fp);
                    if (unfinished) offPending.add(fp);
                    else offPending.delete(fp);
                }
                return { ...s, on: m, behind, ended, offPending, pending: done(s.pending) };
            });
            if (unfinished) toast.show('bad', t('pub.ft.tester.off_unfinished'));
        } catch (e) {
            setSt((s) => ({ ...s, pending: done(s.pending) }));
            const k = inboxFailureKey(e);
            toast.show('bad', k === 'pub.fail.generic' ? explainFailure(t, e).message : t(k));
        }
    };
    const busy = action.busy !== null;
    const isWaiting = (p: PersonRow) => !p.revoked && p.recipient != null && (waiting?.has(p.recipient.id) ?? false);
    const current = people.filter((p) => !p.revoked);
    const removed = people.filter((p) => p.revoked);
    const nobody = current.length === 0 && relayOnly.length === 0;
    const rows = current.length + relayOnly.length + (everyone ? 1 : 0);
    let n = 0;
    const isLast = () => ++n === rows;
    const everyoneBehind = everyone?.behind === true && everyone.onReplace != null;
    // The one test phone that carries the «needs an update place» line.
    const placeLineFp =
        st.shown && updatePlace?.missing === true
            ? current.map((p) => p.recipient?.fingerprint_hex?.toLowerCase() ?? '').find((fp) => fp !== '' && st.on.has(fp))
            : undefined;

    const personRow = (p0: PersonRow) => {
        const fp0 = p0.recipient?.fingerprint_hex?.toLowerCase() ?? '';
        // Switched here (on, or off with the file still carrying the
        // slot): the page's list has not been read again yet.
        const p =
            p0.recipient && st.behind.get(fp0) === fileStamp(p0.file)
                ? { ...p0, recipient: { ...p0.recipient, file_behind: true } }
                : p0;
        const state = personStateOf(p, isWaiting(p));
        const r = p.recipient;
        // A file for this person and their switch are not changed at
        // once: the shell takes them one after the other, in either order,
        // and the switch's answer ("needs a new file") is about the file
        // that was here when it was pressed. A file made in between would
        // read as ready without the test member (review of 9be3e78c). So
        // while their switch is saving, nothing makes them a file; while
        // their file is being made, the switch waits and says so.
        const switchSaving = st.pending.has(fp0);
        const makingFile = r != null && action.busy === `remake:${r.id}`;
        const fileBusy = busy || switchSaving;
        const b = STATE_BADGE[state];
        const fill = (k: string) => t(k).replace(/\{name\}/g, p.label);
        // Switched on here and their file lacks the test slot: the new
        // file is what turns test mode on (finding c).
        const forTest = st.on.has(fp0) && (st.behind.get(fp0) === fileStamp(p0.file) || p0.recipient?.file_needs_test === true);
        const replace = (x: RecipientSummary) => (forTest ? onReplace(x, 'test') : onReplace(x));
        const tap =
            state === 'ready'
                ? () => onSend(p)
                : state === 'no_file' && r
                  ? () => onRemake(r)
                  : state === 'behind' && r
                    ? () => replace(r)
                    : state === 'waiting'
                      ? onWaitingTap
                      : undefined;
        const items: MenuItem[] = [];
        if (r && state !== 'waiting') {
            items.push({
                id: 'replace',
                label: t('pub.people.replace'),
                icon: 'refresh',
                disabled: fileBusy,
                onSelect: () => replace(r),
            });
            if (onLinks) {
                items.push({
                    id: 'links',
                    label: t('pub.links.menu'),
                    icon: 'link',
                    disabled: busy,
                    onSelect: () => onLinks(r),
                });
            }
            items.push({
                id: 'remove',
                label: t('pub.people.remove_access'),
                icon: 'trash',
                tone: 'danger',
                disabled: busy,
                onSelect: () => onRemoveAccess(r),
            });
        }
        const trailing = (
            <>
                {state === 'ready' && (
                    <IconButton
                        label={fill('pub.people.send_to')}
                        dataButton="person-send"
                        disabled={busy}
                        onClick={() => onSend(p)}
                        style={{ color: 'var(--gold-warm)' }}
                    >
                        <Icon name="share" size={20} />
                    </IconButton>
                )}
                {state === 'behind' && r && (
                    <IconButton
                        label={t('pub.people.replace')}
                        dataButton="person-replace"
                        disabled={fileBusy}
                        onClick={() => replace(r)}
                        style={{ color: 'var(--gold-warm)' }}
                    >
                        <Icon name="refresh" size={20} />
                    </IconButton>
                )}
                {state === 'no_file' && r && (
                    <IconButton
                        label={t('pub.people.remake')}
                        dataButton="person-remake"
                        disabled={fileBusy}
                        onClick={() => onRemake(r)}
                        style={{ color: 'var(--gold-warm)' }}
                    >
                        <Icon name="refresh" size={20} />
                    </IconButton>
                )}
                <OverflowMenu label={t('ui.more')} title={p.label} items={items} dataButton="person-more" />
            </>
        );
        return (
            <div key={p.key} data-person={p.label} data-person-state={state}>
                <ListRow
                    leading={<Avatar name={p.label} />}
                    title={p.label}
                    badge={
                        <Badge tone={b.tone} size="sm">
                            {t(b.key)}
                        </Badge>
                    }
                    trailing={trailing}
                    stack={false}
                    onClick={fileBusy ? undefined : tap}
                    last={isLast() && !(st.shown && r && state !== 'waiting')}
                />
                {st.shown && r && state !== 'waiting' && (
                    <div
                        data-testid="tester-switch"
                        data-on={st.on.has(fp0) ? '1' : st.offPending.has(fp0) ? 'pending' : '0'}
                        data-busy={switchSaving || makingFile ? '1' : undefined}
                        aria-busy={switchSaving || makingFile || undefined}
                        style={{ paddingInlineStart: 48, paddingBlock: 6, borderBlockEnd: '1px solid var(--line-soft)' }}
                    >
                        {/* Not tied to the page's other actions: the shell
                            holds the relay for one change at a time, so a
                            switch pressed beside a send just waits its
                            turn, and says so (walk 2026-12-14). The one
                            exception is a file being made for this person
                            (see makingFile). */}
                        <Toggle
                            checked={st.pending.get(fp0) ?? st.on.has(fp0)}
                            dataButton="tester-toggle"
                            label={<span style={{ fontSize: 13 }}>{t('pub.ft.tester.toggle')}</span>}
                            subtitle={
                                switchSaving ? (
                                    <span data-testid="tester-saving">{t('pub.fb.saving')}</span>
                                ) : makingFile ? (
                                    <span data-testid="tester-making">{t('pub.recipients.rotating')}</span>
                                ) : st.on.has(fp0) ? (
                                    <span data-testid="tester-until">
                                        {t('pub.ft.tester.until').replace('{date}', dayOf(locale, st.on.get(fp0) ?? ''))}
                                    </span>
                                ) : st.offPending.has(fp0) ? (
                                    <span data-testid="tester-off-pending" style={{ color: 'var(--amber)' }}>
                                        {t('pub.ft.tester.off_unfinished')}
                                    </span>
                                ) : st.ended.has(fp0) ? (
                                    <span data-testid="tester-ended">
                                        {t('pub.ft.tester.ended').replace('{date}', dayOf(locale, st.ended.get(fp0) ?? ''))}
                                    </span>
                                ) : undefined
                            }
                            onChange={(next) => {
                                if (!makingFile) void flip(r, next);
                            }}
                        />
                        {st.offPending.has(fp0) && !st.on.has(fp0) && (
                            <div style={{ paddingBlockStart: 6 }}>
                                <Button
                                    variant="secondary"
                                    size="compact"
                                    leading="refresh"
                                    dataButton="tester-off-retry"
                                    disabled={switchSaving || makingFile}
                                    onClick={() => void flip(r, false)}
                                >
                                    {t('common.retry')}
                                </Button>
                            </div>
                        )}
                        {placeLineFp === fp0 && updatePlace && (
                            <div
                                data-testid="tester-needs-place"
                                style={{ display: 'grid', gap: 6, justifyItems: 'start', paddingBlockStart: 6 }}
                            >
                                <span style={{ fontSize: 13, lineHeight: 1.5, color: 'var(--amber)' }}>
                                    {t('pub.ft.tester.needs_place')}
                                </span>
                                <Button
                                    variant="secondary"
                                    size="compact"
                                    dataButton="tester-place-on"
                                    disabled={busy}
                                    onClick={updatePlace.onTurnOn}
                                >
                                    {t('pub.ft.tester.place_on')}
                                </Button>
                            </div>
                        )}
                    </div>
                )}
            </div>
        );
    };

    return (
        <section style={{ display: 'flex', flexDirection: 'column', gap: 8 }} data-testid="people">
            <header
                style={{
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    gap: 12,
                    minHeight: 44,
                }}
            >
                <h2 style={H2}>{t('pub.people.title')}</h2>
                <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                    <Button
                        variant={nobody ? 'primary' : 'secondary'}
                        size="compact"
                        leading="plus"
                        onClick={onAdd}
                        aria-label={t('pub.people.add')}
                        dataButton="add-person"
                    >
                        {t('pub.people.add_short')}
                    </Button>
                    {onRefile && current.length > 0 && (
                        <OverflowMenu
                            label={t('ui.more')}
                            title={t('pub.people.title')}
                            dataButton="people-more"
                            items={[
                                {
                                    id: 'refile',
                                    label: t('pub.refile.menu'),
                                    icon: 'refresh',
                                    disabled: busy,
                                    onSelect: onRefile,
                                },
                            ]}
                        />
                    )}
                </span>
            </header>

            {notice}

            {nobody && !everyone && !loading && <div style={SUB}>{t('pub.people.empty')}</div>}

            {rows > 0 && (
                <Card>
                    {current.map(personRow)}
                    {/* PB-2: someone the relay lets in that this phone has
                        no name for. The relay's name is the only handle. */}
                    {relayOnly.length > 0 && (
                        <div data-testid="relay-only">
                            {relayOnly.map((u) => (
                                <div key={u} data-relay-user={u}>
                                    <ListRow
                                        leading={<Avatar name="?" />}
                                        title={t('pub.people.unknown')}
                                        subtitle={
                                            <span dir="ltr" style={{ fontFamily: 'var(--font-mono)', fontSize: 12 }}>
                                                {u}
                                            </span>
                                        }
                                        stack={false}
                                        trailing={
                                            onRemoveRelayOnly ? (
                                                <OverflowMenu
                                                    label={t('ui.more')}
                                                    title={t('pub.people.unknown')}
                                                    dataButton={`relay-only-more-${u}`}
                                                    items={[
                                                        {
                                                            id: `relay-only-remove-${u}`,
                                                            label: t('pub.people.remove_access'),
                                                            icon: 'trash',
                                                            tone: 'danger',
                                                            disabled: busy,
                                                            onSelect: () => onRemoveRelayOnly(u),
                                                        },
                                                    ]}
                                                />
                                            ) : undefined
                                        }
                                        last={isLast()}
                                    />
                                </div>
                            ))}
                        </div>
                    )}
                    {everyone && (
                        <div data-testid="everyone-row" data-everyone-state={everyoneBehind ? 'behind' : 'ready'}>
                            <ListRow
                                leading={
                                    <span
                                        aria-hidden
                                        style={{
                                            width: 36,
                                            height: 36,
                                            borderRadius: '50%',
                                            background: 'var(--surface-3)',
                                            color: 'var(--fg)',
                                            display: 'inline-flex',
                                            alignItems: 'center',
                                            justifyContent: 'center',
                                        }}
                                    >
                                        <Icon name="people" size={20} />
                                    </span>
                                }
                                title={t('pub.everyone.row')}
                                badge={
                                    everyoneBehind ? (
                                        <Badge tone={STATE_BADGE.behind.tone} size="sm">
                                            {t(STATE_BADGE.behind.key)}
                                        </Badge>
                                    ) : undefined
                                }
                                stack={false}
                                onClick={busy ? undefined : everyoneBehind ? everyone.onReplace : everyone.onSend}
                                trailing={
                                    <>
                                        {everyoneBehind && everyone.onReplace ? (
                                            <IconButton
                                                label={t('pub.everyone.replace')}
                                                dataButton="everyone-replace"
                                                disabled={busy}
                                                onClick={everyone.onReplace}
                                                style={{ color: 'var(--gold-warm)' }}
                                            >
                                                <Icon name="refresh" size={20} />
                                            </IconButton>
                                        ) : (
                                            <IconButton
                                                label={t('pub.send.title.everyone')}
                                                dataButton="everyone-send"
                                                disabled={busy}
                                                onClick={everyone.onSend}
                                                style={{ color: 'var(--gold-warm)' }}
                                            >
                                                <Icon name="share" size={20} />
                                            </IconButton>
                                        )}
                                        <OverflowMenu
                                            label={t('ui.more')}
                                            title={t('pub.everyone.row')}
                                            dataButton="everyone-more"
                                            items={[
                                                {
                                                    id: 'everyone',
                                                    label: t('pub.more.everyone_about'),
                                                    icon: 'info',
                                                    onSelect: everyone.onAbout,
                                                },
                                            ]}
                                        />
                                    </>
                                }
                                last={isLast()}
                            />
                        </div>
                    )}
                </Card>
            )}

            {/* People whose access is gone are history, not something to
                do: folded, at the end (H-17). */}
            {removed.length > 0 && (
                <Disclosure
                    summary={t('pub.people.removed').replace('{n}', num(locale, removed.length))}
                    dataButton="people-removed"
                >
                    <Card>
                        {removed.map((p, i) => (
                            <ListRow
                                key={p.key}
                                leading={<Avatar name={p.label} />}
                                title={p.label}
                                subtitle={t('pub.people.state.removed')}
                                stack={false}
                                trailing={
                                    p.recipient ? (
                                        <OverflowMenu
                                            label={t('ui.more')}
                                            title={p.label}
                                            dataButton="person-more"
                                            items={[
                                                {
                                                    id: 'remove-from-list',
                                                    label: t('pub.people.remove_from_list'),
                                                    icon: 'trash',
                                                    disabled: busy,
                                                    onSelect: () => onRemoveFromList(p.recipient!),
                                                },
                                            ]}
                                        />
                                    ) : undefined
                                }
                                last={i === removed.length - 1}
                            />
                        ))}
                    </Card>
                </Disclosure>
            )}
            {toast.node}
        </section>
    );
}

const SUB: React.CSSProperties = { fontSize: 13, color: 'var(--muted)', lineHeight: 1.5 };

const H2: React.CSSProperties = {
    fontFamily: 'var(--font-display)',
    fontSize: 20,
    fontWeight: 500,
    lineHeight: 1.2,
    margin: 0,
    color: 'var(--fg)',
};
