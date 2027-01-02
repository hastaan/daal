// ReportsInbox — «صندوق گزارش‌ها» (specs/field-test-v1.md §7, §10.3).
//
// Test phones send their reports to an Apps Script inbox on a Google
// account made for Daal (a project of its own, never the update
// channel's script). Not connected: copy the script, paste it as a new
// project on that account, paste the web app address
// back, Connect (the wizard checks it is the inbox, not the update
// channel, and that it can keep a file). Connected: "Get new reports"
// pulls, joins and opens them on this phone; one row per report, every
// row marked "Sender not verified" (anyone with a tester's file can
// send one); a tap opens the full viewer. "Paste a report" opens a
// report a tester copied as text.

import { useCallback, useEffect, useState } from 'react';
import { Badge, Button, Input, ListRow, Sheet, Textarea, useToast } from '../design/primitives';
import { Wizard } from './wizardCommands';
import type { FetchResult, InboxItem, InboxScript, InboxStatus } from './wizardCommands';
import { writeClipboardText } from '../lib/clipboard';
import { formatDate } from '../lib/format';
import { num, useLocale } from './ui';
import { FieldTestReport, jsonSaver } from './ReportViewer';
import type { ReportApi } from './ReportViewer';
import { inboxFailureKey, parseFieldTest } from './fieldTestView';
import type { FieldTestView } from './fieldTestView';
import { deadFamilies } from './deadWays';
import type { WayReport } from './deadWays';
import { familyLabel } from '../lib/familyName';

export interface InboxApi {
    status(): Promise<InboxStatus>;
    script(): Promise<InboxScript>;
    connect(url: string): Promise<InboxStatus>;
    fetch(): Promise<FetchResult>;
    list(): Promise<InboxItem[]>;
    get(id: string): Promise<string>;
    remove(id: string): Promise<void>;
    openText(text: string): Promise<string>;
    copy(text: string): Promise<void>;
    /** Absent where a download goes nowhere (Android): the viewer copies. */
    saveJson?(name: string, json: string): Promise<void>;
}

export const inboxApi: InboxApi = {
    status: () => Wizard.reportInboxStatus(),
    script: () => Wizard.reportInboxScript(),
    connect: (url) => Wizard.reportInboxConnect(url),
    fetch: () => Wizard.reportInboxFetch(),
    list: () => Wizard.reportInboxList(),
    get: (id) => Wizard.reportInboxGet(id),
    remove: (id) => Wizard.reportInboxDelete(id),
    openText: (text) => Wizard.reportOpenText(text),
    copy: (text) => writeClipboardText(text).then(() => undefined),
    saveJson: jsonSaver(),
};

/** "Get new reports" asks again while the inbox says there is more. One
 *  round is 25 parts (report_inbox.rs PULL_MAX), kept as they come. */
const MAX_ROUNDS = 40;

/** The newest reports read for the "stopped for everyone" line, and how
 *  old they may be. */
const WARN_REPORTS = 40;
const WARN_AGE_MS = 7 * 24 * 3600_000;

const SUB: React.CSSProperties = { fontSize: 13, lineHeight: 1.55, color: 'var(--muted)', margin: 0 };
const MONO_MUTED: React.CSSProperties = { fontFamily: 'var(--font-mono)', fontSize: 12, color: 'var(--muted)' };

interface Open {
    id: string;
    tester: string;
    view: FieldTestView;
    raw: string;
}

export function ReportsInbox({ t, onClose, api = inboxApi }: { t: (k: string) => string; onClose: () => void; api?: InboxApi }) {
    const locale = useLocale();
    const toast = useToast();
    const [status, setStatus] = useState<InboxStatus | null>(null);
    const [items, setItems] = useState<InboxItem[]>([]);
    const [url, setUrl] = useState('');
    const [busy, setBusy] = useState<'connect' | 'fetch' | 'open' | 'paste' | null>(null);
    const [failure, setFailure] = useState<string | null>(null);
    const [result, setResult] = useState<string | null>(null);
    const [pasting, setPasting] = useState(false);
    const [pasted, setPasted] = useState('');
    const [open, setOpen] = useState<Open | null>(null);
    const [dead, setDead] = useState<string[]>([]);

    /** Reads the inbox again; the list it read (empty when it read none). */
    const reload = useCallback(async (): Promise<InboxItem[]> => {
        try {
            const s = await api.status();
            setStatus(s);
            if (s.connected || s.reports > 0) {
                const list = await api.list();
                setItems(list);
                return list;
            }
        } catch (e) {
            setFailure(t(inboxFailureKey(e)));
        }
        return [];
    }, [api, t]);

    useEffect(() => {
        void reload();
    }, [reload]);

    // What stopped working for everyone, from the reports on this phone.
    // Best effort: a report that cannot be read is left out.
    useEffect(() => {
        let live = true;
        void (async () => {
            const now = Date.now();
            const recent = items
                .map((it) => ({ it, at: Date.parse(it.made_at) }))
                .filter(({ it, at }) => it.slot_ref && at <= now && now - at < WARN_AGE_MS)
                .sort((a, b) => b.at - a.at)
                .slice(0, WARN_REPORTS);
            const read: WayReport[] = [];
            for (const { it } of recent) {
                try {
                    read.push({ who: it.slot_ref, raw: await api.get(it.id) });
                } catch {
                    // Gone, or not readable with this phone's key.
                }
                if (!live) return;
            }
            setDead(deadFamilies(read, now));
        })();
        return () => {
            live = false;
        };
    }, [api, items]);

    const deadNames = dead.map((f) => familyLabel(t, f)).filter((v): v is string => !!v);

    // The script and its manifest (appsscript.json: the web app's
    // settings and the Drive scope) are pasted as two files.
    const copyScript = async (part: 'script' | 'manifest') => {
        setFailure(null);
        try {
            const s = await api.script();
            await api.copy(part === 'script' ? s.script : s.manifest);
            toast.show('good', t('ui.copied'));
        } catch (e) {
            setFailure(t(inboxFailureKey(e)));
        }
    };

    const connect = async () => {
        setBusy('connect');
        setFailure(null);
        try {
            setStatus(await api.connect(url.trim()));
            setUrl('');
            setItems(await api.list());
        } catch (e) {
            setFailure(t(inboxFailureKey(e)));
        } finally {
            setBusy(null);
        }
    };

    const fetchNew = async () => {
        setBusy('fetch');
        setFailure(null);
        setResult(null);
        let got = 0;
        try {
            for (let round = 0; round < MAX_ROUNDS; round++) {
                const r = await api.fetch();
                got += r.new_reports;
                if (!r.more) break;
            }
            setResult(got > 0 ? t(got === 1 ? 'pub.ft.inbox.got.one' : 'pub.ft.inbox.got').replace('{n}', num(locale, got)) : t('pub.ft.inbox.none'));
        } catch (e) {
            setFailure(t(inboxFailureKey(e)));
        } finally {
            setBusy(null);
            await reload();
        }
    };

    const show = (id: string, tester: string, raw: string): boolean => {
        const view = parseFieldTest(raw);
        if (!view) return false;
        setOpen({ id, tester, view, raw });
        return true;
    };

    const openItem = async (it: InboxItem) => {
        setBusy('open');
        setFailure(null);
        try {
            const raw = await api.get(it.id);
            if (!show(it.id, it.tester, raw)) setFailure(t('netTest.open.notReport'));
        } catch (e) {
            setFailure(t(inboxFailureKey(e)));
        } finally {
            setBusy(null);
        }
    };

    const openPasted = async () => {
        setBusy('paste');
        setFailure(null);
        try {
            const raw = await api.openText(pasted);
            // The list as read now (the pasted report is on it): `items`
            // here is the list from before the paste.
            const fresh = await reload();
            const v = parseFieldTest(raw);
            const id = v?.reportId ?? '';
            const tester = fresh.find((i) => i.id === id)?.tester ?? '';
            if (!show(id, tester, raw)) setFailure(t('netTest.open.notReport'));
            else {
                setPasted('');
                setPasting(false);
            }
        } catch (e) {
            setFailure(t(inboxFailureKey(e)));
        } finally {
            setBusy(null);
        }
    };

    const remove = async (id: string) => {
        try {
            await api.remove(id);
            setOpen(null);
            await reload();
        } catch (e) {
            setFailure(t(inboxFailureKey(e)));
        }
    };

    const when = (it: InboxItem): string => {
        const ms = Date.parse(it.made_at);
        // formatDate takes a Date or Unix SECONDS, never milliseconds.
        return Number.isNaN(ms) ? '' : formatDate(locale, new Date(ms), 'dayTime');
    };

    const reportApi: ReportApi = {
        pick: async () => null,
        open: async () => '',
        copy: api.copy,
        saveJson: api.saveJson,
    };

    return (
        <Sheet title={t('pub.ft.inbox.title')} width={600} onClose={() => (open ? setOpen(null) : busy === null && onClose())}>
            <div style={{ display: 'grid', gap: 14 }} data-testid="reports-inbox" data-connected={status ? String(status.connected) : 'unknown'}>
                {failure && (
                    <p role="alert" data-testid="inbox-failure" style={{ ...SUB, color: 'var(--red)' }}>
                        {failure}
                    </p>
                )}

                {open && (
                    <>
                        <div>
                            <Button variant="ghost" size="compact" leading="back" dataButton="inbox-back" onClick={() => setOpen(null)}>
                                {t('ui.back')}
                            </Button>
                        </div>
                        <FieldTestReport
                            t={t}
                            view={open.view}
                            raw={open.raw}
                            tester={open.tester}
                            api={reportApi}
                            actions={
                                open.id ? (
                                    <Button variant="ghost" leading="trash" dataButton="inbox-delete" onClick={() => void remove(open.id)}>
                                        {t('common.remove')}
                                    </Button>
                                ) : undefined
                            }
                        />
                    </>
                )}

                {!open && status && !status.connected && (
                    <section style={{ display: 'grid', gap: 12 }} data-testid="inbox-setup">
                        <p style={SUB}>{t('pub.ft.inbox.account_note')}</p>
                        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                            <Button variant="secondary" leading="copy" dataButton="inbox-copy-script" onClick={() => void copyScript('script')}>
                                {t('pub.ft.inbox.copy_script')}
                            </Button>
                            <Button variant="secondary" leading="copy" dataButton="inbox-copy-manifest" onClick={() => void copyScript('manifest')}>
                                {t('pub.ft.inbox.copy_manifest')}
                            </Button>
                        </div>
                        <label style={{ display: 'grid', gap: 6 }}>
                            <span style={{ fontSize: 13, color: 'var(--fg)' }}>{t('pub.ft.inbox.url')}</span>
                            <Input
                                dir="ltr"
                                value={url}
                                placeholder={t('pub.ft.inbox.paste_hint')}
                                autoComplete="off"
                                spellCheck={false}
                                data-testid="inbox-url"
                                onChange={(e) => setUrl(e.target.value)}
                            />
                        </label>
                        <div>
                            <Button dataButton="inbox-connect" disabled={busy !== null || url.trim() === ''} onClick={() => void connect()}>
                                {t('pub.ft.inbox.connect')}
                            </Button>
                        </div>
                    </section>
                )}

                {!open && status?.connected && (
                    <section style={{ display: 'grid', gap: 12 }} data-testid="inbox-connected">
                        <p style={{ ...SUB, color: 'var(--green)' }}>{t('pub.ft.inbox.connected')}</p>
                        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                            <Button leading="refresh" dataButton="inbox-fetch" disabled={busy !== null} onClick={() => void fetchNew()}>
                                {busy === 'fetch' ? t('pub.ft.inbox.fetching') : t('pub.ft.inbox.fetch')}
                            </Button>
                            <Button variant="secondary" leading="paste" dataButton="inbox-paste" disabled={busy !== null} onClick={() => setPasting((p) => !p)}>
                                {t('pub.ft.inbox.paste')}
                            </Button>
                        </div>
                        {result && (
                            <p style={SUB} data-testid="inbox-result">
                                {result}
                            </p>
                        )}
                        {pasting && (
                            <div style={{ display: 'grid', gap: 8 }}>
                                <Textarea
                                    dir="ltr"
                                    rows={5}
                                    value={pasted}
                                    spellCheck={false}
                                    data-testid="inbox-paste-text"
                                    onChange={(e) => setPasted(e.target.value)}
                                />
                                <div>
                                    <Button dataButton="inbox-paste-open" disabled={busy !== null || pasted.trim() === ''} onClick={() => void openPasted()}>
                                        {busy === 'paste' ? t('pub.report.opening') : t('ui.paste')}
                                    </Button>
                                </div>
                            </div>
                        )}
                    </section>
                )}

                {!open && deadNames.length > 0 && (
                    <p role="status" data-testid="inbox-dead-ways" style={{ ...SUB, color: 'var(--amber)' }}>
                        {t('pub.ft.inbox.dead_ways').replace('{ways}', deadNames.join(locale === 'fa' ? '، ' : ', '))}
                    </p>
                )}

                {!open && items.length > 0 && (
                    <div data-testid="inbox-list">
                        {items.map((it, i) => (
                            <div key={it.id} data-report={it.id}>
                                <ListRow
                                    title={<span dir="auto">{it.tester || it.slot_ref || '-'}</span>}
                                    subtitle={
                                        <span>
                                            <bdi dir="ltr" style={MONO_MUTED}>
                                                {it.trigger}
                                            </bdi>
                                            {when(it) ? ` · ${when(it)}` : ''}
                                        </span>
                                    }
                                    badge={
                                        <Badge tone="warn" size="sm">
                                            {t('pub.ft.inbox.unverified')}
                                        </Badge>
                                    }
                                    chevron
                                    stack={false}
                                    onClick={busy === null ? () => void openItem(it) : undefined}
                                    dataButton={`inbox-row-${it.id}`}
                                    last={i === items.length - 1}
                                />
                            </div>
                        ))}
                    </div>
                )}
            </div>
            {toast.node}
        </Sheet>
    );
}
