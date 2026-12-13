// fieldTest — test mode on a test phone (specs/field-test-v1.md §10.1,
// §10.2), as the person's screens show it.
//
// A phone the publisher marked as a test phone records what happens and
// sends sealed reports to the publisher's inbox. While that is so the
// person sees it: a marker "Test mode until {date}" on the main screen and
// on Status, and both "Copy a report" buttons copy a SEALED report (the
// armored text the engine made, which only the publisher can open)
// instead of the plain diagnostics.
//
// Test mode off — the release, a phone not marked, an engine without the
// field test, an engine that does not answer — draws nothing new: every
// screen is exactly what it was. A failure here never touches connecting.

import { useEffect, useState } from 'react';
import type { D2Contract, FieldTestReport, FieldTestStatus } from '../contract/D2Contract';
import type { Locale } from './i18n';
import { toFaDigits } from './i18n';
import { formatDate, formatTime, isolate } from './format';

/** Test mode off: what every failure, a missing command and an engine
 *  built without the field test read as. */
export const FIELD_TEST_OFF: FieldTestStatus = Object.freeze({
    compiled: true,
    on: false,
    until: '',
    queued: 0,
    sent: 0,
    lastSent: '',
    lastTry: '',
}) as FieldTestStatus;

/** An engine built without the field test (`nofieldtest`, every shipped
 *  release): off for good. */
export const NOT_COMPILED: FieldTestStatus = Object.freeze({ ...FIELD_TEST_OFF, compiled: false }) as FieldTestStatus;

const DAY = /^(\d{4})-(\d{2})-(\d{2})$/;
const LAST_TRY = new Set(['ok', 'failed', 'skipped']);

function count(v: unknown): number {
    return typeof v === 'number' && Number.isInteger(v) && v >= 0 ? v : 0;
}

function obj(raw: unknown): Record<string, unknown> | null {
    let v = raw;
    if (typeof v === 'string') {
        try {
            v = JSON.parse(v);
        } catch {
            return null;
        }
    }
    return v !== null && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : null;
}

/** `engine_fieldtest_status` (§11.1), read strictly: on only when the
 *  engine says, in so many words, that it has the field test AND that it
 *  is on. Anything else is off. */
export function parseFieldTestStatus(raw: unknown): FieldTestStatus {
    const o = obj(raw);
    if (o && o.compiled === false) return NOT_COMPILED;
    if (!o || o.compiled !== true || o.on !== true) return FIELD_TEST_OFF;
    const until = typeof o.until === 'string' && DAY.test(o.until) ? o.until : '';
    const lastSent = typeof o.last_sent === 'string' && !Number.isNaN(Date.parse(o.last_sent)) ? o.last_sent : '';
    const lastTry = typeof o.last_try === 'string' && LAST_TRY.has(o.last_try) ? (o.last_try as FieldTestStatus['lastTry']) : '';
    return { compiled: true, on: true, until, queued: count(o.queued), sent: count(o.sent), lastSent, lastTry };
}

/** `engine_fieldtest_report("person")` (§11.1): the armored text, or a
 *  refusal. Text that is not armor (empty, or JSON) is never copied. */
export function parseFieldTestReport(raw: unknown): FieldTestReport {
    const o = obj(raw);
    if (!o) return { kind: 'refused', reason: 'error' };
    if (typeof o.refused === 'string') return { kind: 'refused', reason: o.refused || 'error' };
    const armor = typeof o.armor === 'string' ? o.armor.trim() : '';
    if (armor === '' || armor.startsWith('{') || armor.startsWith('[')) return { kind: 'refused', reason: 'error' };
    return { kind: 'armor', armor, chunks: count(o.chunks), queued: o.queued === true };
}

/** "2027-02-10" as that calendar day (local), or null. */
export function untilDay(s: string): Date | null {
    const m = DAY.exec(s);
    if (!m) return null;
    const d = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
    return Number.isNaN(d.getTime()) || d.getDate() !== Number(m[3]) ? null : d;
}

/** "Test mode until 10 Feb 2027" / «حالت تست تا ۲۲ بهمن ۱۴۰۵». */
export function markerText(t: (k: string) => string, locale: Locale, st: FieldTestStatus): string {
    const d = untilDay(st.until);
    const date = d ? formatDate(locale, d) : isolate(locale === 'fa' ? toFaDigits(st.until) : st.until);
    return t('ft.marker').replace('{date}', date);
}

/** One hour, in ms. */
const HOUR_MS = 3_600_000;

/** The Details line: "{n} waiting, last sent {time}", or "… none sent yet".
 *
 *  `last_sent` is the START OF THE UTC HOUR the last report was delivered
 *  in, never the minute (specs/field-test-v1.md §3.6, §10.2, §11.1: every
 *  ABI output stays hour-bucketed). So {time} is that hour as a window —
 *  "13 Dec 2026, 10:00–11:00" — not a clock time it never was: shown as
 *  "10:00" it looked exact, did not move for later sends in the same
 *  hour, and at a half-hour offset (Iran, UTC+3:30) read as a precise
 *  "13:30" up to 59 minutes early. */
export function queueText(t: (k: string) => string, locale: Locale, st: FieldTestStatus): string {
    const n = locale === 'fa' ? toFaDigits(String(st.queued)) : String(st.queued);
    // Nothing waiting has its own sentence: "0 waiting" reads as a count,
    // and in Persian «۰ گزارش در صف» is not how an app says it.
    const zero = st.queued === 0 ? '.zero' : '';
    const at = st.lastSent ? new Date(Date.parse(st.lastSent)) : null;
    if (!at || Number.isNaN(at.getTime())) return t(`ft.queue.none${zero}`).replace('{n}', n);
    const end = new Date(at.getTime() + HOUR_MS);
    // The hour window: "9:00–10:00" in English, «۹:۰۰ تا ۱۰:۰۰» in Persian.
    const dash = locale === 'fa' ? ' تا ' : '–';
    const time = `${formatDate(locale, at, 'dayTime')}${dash}${formatTime(locale, end)}`;
    return t(`ft.queue${zero}`).replace('{n}', n).replace('{time}', time);
}

/** `t` with the "Copy a report" label of a sheet this page does not draw
 *  itself (RecoverySheet) swapped for the test-mode one. Off: `t` itself. */
export function withReportLabel(t: (k: string) => string, on: boolean, key: string): (k: string) => string {
    if (!on) return t;
    return (k: string) => (k === key ? t('ft.report') : t(k));
}

/** How often a page asks again. The answer changes when a report is
 *  queued or sent, or when the publisher turns test mode off. */
export const FIELD_TEST_POLL_MS = 15_000;

/** Test mode as the engine says now. Off until it answers, off when it
 *  does not, off on a host without the command. */
export function useFieldTestStatus(contract: D2Contract, pollMs: number = FIELD_TEST_POLL_MS): FieldTestStatus {
    const [st, setSt] = useState<FieldTestStatus>(FIELD_TEST_OFF);
    useEffect(() => {
        if (typeof contract.fieldTestStatus !== 'function') return;
        let cancelled = false;
        const tick = async () => {
            let next = FIELD_TEST_OFF;
            try {
                next = (await contract.fieldTestStatus?.()) ?? FIELD_TEST_OFF;
            } catch {
                next = FIELD_TEST_OFF;
            }
            if (cancelled) return;
            setSt((prev) => (sameStatus(prev, next) ? prev : next));
            // A build without the field test never turns it on: stop asking.
            if (!next.compiled) clearInterval(id);
        };
        const id = setInterval(() => void tick(), pollMs);
        void tick();
        return () => {
            cancelled = true;
            clearInterval(id);
        };
    }, [contract, pollMs]);
    return st;
}

function sameStatus(a: FieldTestStatus, b: FieldTestStatus): boolean {
    return (
        a.compiled === b.compiled &&
        a.on === b.on &&
        a.until === b.until &&
        a.queued === b.queued &&
        a.sent === b.sent &&
        a.lastSent === b.lastSent &&
        a.lastTry === b.lastTry
    );
}

/** The test-mode "Copy a report": the sealed report's armored text to
 *  the clipboard. 'done', or 'failed' for a refusal, a missing command or
 *  a clipboard that would not take it. Never the plain diagnostics: the
 *  button said only the publisher can read what it copies. */
export async function copySealedReport(
    contract: D2Contract,
    write: (text: string) => Promise<void>,
): Promise<'done' | 'failed'> {
    let r: FieldTestReport;
    try {
        r = typeof contract.fieldTestReport === 'function' ? await contract.fieldTestReport() : { kind: 'refused', reason: 'off' };
    } catch {
        return 'failed';
    }
    if (r.kind !== 'armor') return 'failed';
    try {
        await write(r.armor);
        return 'done';
    } catch {
        return 'failed';
    }
}
