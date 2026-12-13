// The relay page, as the owner asked for it after one real session:
// each section does one job under a plain name, one short sentence is
// visible per section, no two buttons differ only by a noun nobody
// explained, and the internal build artefact is not in the list of
// files to hand out.
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import en from '../i18n/d2/d2-extra.en.json';
import fa from '../i18n/d2/d2-extra.fa.json';
import pageSource from './PublisherRecipientsPage.tsx?raw';
import freshSource from './FreshnessPanel.tsx?raw';
import rebuildSource from './RelayRebuild.tsx?raw';
import peopleSource from './PeopleSection.tsx?raw';
import everyoneSource from './EveryoneFileSection.tsx?raw';
import listSource from './RelayListPage.tsx?raw';
import actionSource from './useAction.tsx?raw';
import refileSource from './refile/RefileSheet.tsx?raw';
import publisherPageSource from '../d2pages/PublisherPage.tsx?raw';
import { EveryoneFileSheet, ReplaceEveryoneSheet } from './EveryoneFileSection';
import { DensityProvider } from '../design/DensityProvider';
import { NEEDS_FABLE } from '../test/needsFable';
import { PeopleSection, joinPeople, personState, personStateOf } from './PeopleSection';
import type { ArtifactInfo, RecipientSummary } from './wizardCommands';

const EN = en as Record<string, string>;
const FA = fa as Record<string, string>;
const t = (k: string) => EN[k] ?? `MISSING:${k}`;
const idle = { busy: null, outcome: null };

function person(id: number, over: Partial<RecipientSummary> = {}): RecipientSummary {
    return {
        id,
        name: `r${id}`,
        display_name: `Person ${id}`,
        address_str: `daal1qqqqqqqqqqqqqqqqqqqq${id}`,
        provisioned_at_unix: 1_763_500_000,
        revoked_at_unix: 0,
        ...over,
    } as RecipientSummary;
}
function file(id: number | null, over: Partial<ArtifactInfo> = {}): ArtifactInfo {
    return {
        kind: 'sbpx',
        path: `/stage/${id}.sbpx`,
        exists: true,
        size_bytes: 900,
        modified_at_unix: 1_763_500_000,
        recipient_id: id,
        recipient_label: id == null ? '' : `Person ${id}`,
        ...over,
    };
}
const noop = () => {};

const SOURCES = [pageSource, freshSource, peopleSource, everyoneSource, listSource, actionSource];

describe('relay page copy', () => {
    it('every string the restructured screens use exists in English and Persian', () => {
        const keys = new Set<string>();
        for (const src of SOURCES) {
            for (const m of src.matchAll(/t\(\s*'((?:pub|common)\.[A-Za-z0-9_.]+)'/g)) keys.add(m[1]);
        }
        expect(keys.size).toBeGreaterThan(80);
        for (const k of keys) {
            // The base catalog (not d2-extra) carries a few common.* keys.
            if (k.startsWith('common.') && !(k in EN)) continue;
            expect(EN[k], `en ${k}`).toBeTruthy();
            expect(FA[k], `fa ${k}`).toBeTruthy();
            // An English stand-in listed NEEDS-FABLE waits for its Persian.
            if (!NEEDS_FABLE.has(k)) expect(FA[k], `fa ${k} is still English`).not.toBe(EN[k]);
        }
    });

    it('the relay page is health, People, Details, Danger zone, in that order (C7.2)', () => {
        const order = [
            '<HealthPanel',
            '<PeopleSection',
            "summary={t('pub.details.title')}",
            "summary={t('pub.danger.title')}",
        ].map((m) => pageSource.indexOf(m));
        expect(order.every((i) => i > 0)).toBe(true);
        expect([...order].sort((a, b) => a - b)).toEqual(order);
        // The file for everyone and "Keep files working" are no longer
        // sections of the page (H-23, H-25): they open from the ⋯.
        expect(pageSource.includes('<EveryoneFileSection')).toBe(false);
        expect(pageSource).toContain("label: t('pub.more.everyone')");
        expect(pageSource).toContain("label: t('pub.more.keep')");
        expect(EN['pub.people.title']).toBe('People');
        expect(EN['pub.everyone.title']).toBe('File for everyone');
        expect(EN['pub.keep.title']).toBe('Keep files working');
        expect(EN['pub.danger.title']).toBe('Danger zone');
    });

    it('the lines left visible are short: at most two sentences', () => {
        const visible = [
            'pub.health.hedge',
            'pub.send.everyone_line',
            'pub.keep.summary.can',
            'pub.keep.summary.cannot',
            'pub.people.empty',
            'pub.keep.failing',
        ];
        for (const k of visible) {
            for (const [lang, cat] of [['en', EN], ['fa', FA]] as const) {
                const s = cat[k];
                expect(s.length, `${lang} ${k} length`).toBeLessThanOrEqual(150);
                const stops = [...s.matchAll(/[.!?؟](\s|$)/g)];
                expect(stops.length, `${lang} ${k}`).toBeLessThanOrEqual(2);
            }
        }
        // MUST KEEP 7: hedged, and the limit named.
        expect(EN['pub.health.hedge']).toMatch(/^This phone can't see blocking inside Iran\.$/);
    });

    it('the summary says whether people\'s apps can update themselves, and the privacy cost is said where the choice is made', () => {
        expect(EN['pub.keep.summary.can']).toBe("People's apps can update themselves.");
        expect(EN['pub.keep.summary.cannot']).toBe("People's apps cannot update themselves yet.");
        expect(freshSource.includes('<Collapsible')).toBe(false);
        // CALM-TEXT (pattern H7): the three privacy lines are the page's
        // one fold, last on the page, labelled Details.
        expect(freshSource).toContain('data-testid="keep-privacy"');
        const fold = freshSource.indexOf("<WhatIsThis label={t('ui.details')} dataButton=\"keep-privacy-details\">");
        expect(fold).toBeGreaterThan(freshSource.indexOf("t('pub.fresh.publish.title')"));
        for (const k of ['pub.fresh.privacy.line', 'pub.fresh.privacy.body', 'pub.fresh.privacy.key_line']) {
            expect(freshSource.indexOf(`t('${k}')`), k).toBeGreaterThan(fold);
        }
        expect(EN['pub.fresh.privacy.line']).toMatch(/count your people and see roughly where they are/);
        // MUST KEEP 14 stays visible where the choice is made: the «Add» sheet.
        expect(EN['pub.fresh.add.body']).toMatch(/count your people and see roughly where they are/);
        expect(freshSource).toContain('data-testid="keep-add-cost"');
        // No amber "needs new files" pill by default (H-25).
        expect(freshSource.includes('pub.fresh.pill.manual')).toBe(false);
    });

    it('no two "add" buttons differ only by an unexplained noun', () => {
        // The owner could not tell "+ Add" from "+ Add address".
        expect(pageSource.includes("'pub.recipients.add'")).toBe(false);
        expect(freshSource.includes("'pub.fresh.add.action'")).toBe(false);
        expect(EN['pub.people.add']).toBe('Add a person');
        expect(EN['pub.fresh.add.title']).toBe('Add an update address');
        // …and the second «Add» sits on the row that names its noun
        // ("Update addresses: 1 of 2 needed").
        expect(EN['pub.keep.addresses.count']).toMatch(/^Update addresses/);
        expect(freshSource).toContain("{t('pub.fresh.add.submit')}");
        expect(EN['pub.keep.what']).toBeUndefined();
    });

    it('the internal signed bundle is under Details, not among the files to hand out', () => {
        expect(pageSource.includes('pub.artifacts.raw')).toBe(false);
        const details = pageSource.indexOf("summary={t('pub.details.title')}");
        const raw = pageSource.indexOf('rawArtifact?.exists');
        expect(raw).toBeGreaterThan(details);
        expect(peopleSource.includes('raw')).toBe(false);
        expect(everyoneSource.includes('raw')).toBe(false);
    });

    it('nothing on these screens ends in a silent catch or a grey notice', () => {
        for (const src of [pageSource, freshSource, listSource]) {
            expect(src.includes('setNotice')).toBe(false);
            expect(/set\w*Err(or)?\(String\(e\)\)/.test(src)).toBe(false);
        }
        expect(pageSource.includes('<ActionToast')).toBe(true);
        expect(listSource.includes('<ActionToast')).toBe(true);
    });

    it('every command the page could call before is still called', () => {
        const all = pageSource + freshSource;
        for (const cmd of [
            'shareInvite(', 'shareInviteSbpx(', 'saveSharedSbpToDownloads(', 'saveSbpxToDownloads(',
            'copyPasteable(', 'produceSharedSbp(', 'recipientProvision(', 'recipientRepackSbpx(',
            'recipientRevoke(', 'recipientDelete(', 'recipientList(', 'recipientListRemote(',
            'rotateCredentials(', 'rotateTls(', 'saveRecoveryKey(', 'setOperatorNickname(',
            'listArtifacts(', 'listOperators(', 'freshnessStatus(', 'setFreshnessPackUrl(',
            'publishFreshness(', 'deleteFreshnessEndpoint(', 'addFreshnessEndpoint(',
        ]) {
            expect(all.includes(`Wizard.${cmd}`), cmd).toBe(true);
        }
        for (const part of ['<RotationAdvice', '<AddressSwap', '<RelayRebuild', '<RelayGonePanel', '<QrSendSheet', '<RelayDestroySheet', '<RelayKeptCard']) {
            expect(pageSource.includes(part), part).toBe(true);
        }
        // Wave 8 (review C-tests-rules-5): the address change, the rebuild
        // and the standby switch read the people and the health again.
        expect(pageSource.split('recheckAfterChange();').length - 1).toBe(3);
        expect(pageSource.split('void reloadRecipients();').length - 1).toBeGreaterThanOrEqual(2);
        expect(pageSource).toContain('void Promise.all([reloadOperator(), reloadArtifacts(), reloadRecipients()]);');
    });
});

describe('joinPeople', () => {
    it('makes one row per person, with their own file on it', () => {
        const rows = joinPeople([person(1), person(2)], [
            { ...file(null), kind: 'shared_sbp', path: '/stage/1.shared.sbp' },
            file(2),
            file(1),
        ]);
        expect(rows.map((r) => [r.label, r.file?.path])).toEqual([
            ['Person 1', '/stage/1.sbpx'],
            ['Person 2', '/stage/2.sbpx'],
        ]);
    });

    it('keeps a file reachable when its roster row is gone, and drops a ghost', () => {
        const rows = joinPeople([person(1)], [file(1), file(9), file(8, { exists: false })]);
        expect(rows.map((r) => r.key)).toEqual(['p1', 'f/stage/9.sbpx']);
        expect(rows[1].recipient).toBeNull();
    });

    it('says where each person stands', () => {
        const [ok, missing, removed] = joinPeople(
            [person(1), person(2), person(3, { revoked_at_unix: 5 })],
            [file(1), file(2, { exists: false }), file(3, { exists: false })],
        );
        expect(personState(t, ok)).toBe(EN['pub.people.state.has_file']);
        expect(personStateOf(ok)).toBe('ready');
        expect(personStateOf(missing)).toBe('no_file');
        expect(personStateOf(removed)).toBe('removed');
        expect(personStateOf(ok, true)).toBe('waiting');
        expect(personState(t, missing)).toBe(EN['pub.people.state.no_file']);
        expect(personState(t, removed)).toBe(EN['pub.people.state.removed']);
    });
});

describe('PeopleSection', () => {
    const render = (people: ReturnType<typeof joinPeople>, busy: string | null = null, extra = {}) =>
        renderToStaticMarkup(
            <DensityProvider>
            <PeopleSection
                t={t}
                action={{ busy, outcome: null }}
                loading={false}
                people={people}
                onAdd={noop}
                onSend={noop}
                onRemake={noop}
                onReplace={noop}
                onRemoveAccess={noop}
                onRemoveFromList={noop}
                {...extra}
            />
            </DensityProvider>,
        );
    const count = (html: string, s: string) => html.split(s).length - 1;

    it('with nobody yet, "Add" is the one gold button and the empty line says why', () => {
        const html = render([]);
        expect(html).not.toContain('MISSING:');
        expect(count(html, 'data-button="add-person"')).toBe(1);
        expect(html).toContain(`aria-label="${EN['pub.people.add']}"`);
        expect(html).toContain(EN['pub.people.empty']);
        expect(html).not.toContain(EN['pub.people.line'] ?? 'Each person gets their own file');
    });

    it('one row per person: a badge, ONE send button and a ⋯ — never a row of buttons (H-14)', () => {
        const html = render(joinPeople([person(1)], [file(1)]));
        expect(html).not.toContain('MISSING:');
        expect(count(html, 'data-button="person-send"')).toBe(1);
        expect(count(html, 'data-button="person-more"')).toBe(1);
        expect(html).toContain(`>${EN['pub.people.badge.ready']}<`);
        for (const gone of ['Send file', 'Save file', 'Show as QR code', 'Copy as text', '>Remove access<']) {
            expect(html, gone).not.toContain(gone);
        }
        // The raw address is not on the row (H-20).
        expect(html).not.toContain('daal1qqqq');
        // With someone on the list, "Add" is no longer the gold button.
        expect(html).not.toMatch(/data-button="add-person"[^>]*background:var\(--gold\)/);
    });

    it('offers to make a missing file again, and never to a person whose access was removed', () => {
        const missing = render(joinPeople([person(1)], [file(1, { exists: false })]));
        expect(missing).toContain(`aria-label="${EN['pub.people.remake']}"`);
        expect(missing).toContain(`>${EN['pub.people.badge.no_file']}<`);
        expect(missing).not.toContain('data-button="person-send"');
        const removed = render(joinPeople([person(1, { revoked_at_unix: 9 })], [file(1, { exists: false })]));
        // Removed people are history, folded at the end.
        expect(removed).toContain(EN['pub.people.removed'].replace('{n}', '1'));
        // Re-making would hand a working file back to someone cut off.
        expect(removed).not.toContain(EN['pub.people.remake']);
        expect(removed).not.toContain('data-button="person-send"');
    });

    it('a person waiting for an answer offers no send, and says so', () => {
        const html = render(joinPeople([person(1)], [file(1)]), null, { waiting: new Set([1]) });
        expect(html).toContain(`>${EN['pub.people.badge.needs_answer']}<`);
        expect(html).not.toContain('data-button="person-send"');
    });

    it('while any action runs, the send buttons are locked', () => {
        const html = render(joinPeople([person(1), person(2)], [file(1), file(2)]), 'save:/stage/1.sbpx');
        expect(count(html, 'data-button="person-send" disabled=""')).toBe(2);
    });

    it('the everyone file is one more row, with its own send button', () => {
        const html = render(joinPeople([person(1)], [file(1)]), null, { everyone: { onSend: noop, onAbout: noop } });
        expect(html).toContain('data-testid="everyone-row"');
        // Its title is "File for everyone", with no second line (L8).
        expect(html).toContain(`>${EN['pub.everyone.row']}<`);
        expect(EN['pub.everyone.row']).toBe('File for everyone');
        expect(count(html, 'data-button="everyone-send"')).toBe(1);
    });

    it('uses no physical left/right, so it lays out right-to-left', () => {
        for (const src of [peopleSource, everyoneSource]) {
            expect(/(margin|padding|border)(Left|Right)|textAlign: '(left|right)'|\b(left|right):/.test(src)).toBe(false);
        }
    });
});

describe('EveryoneFileSheet', () => {
    const render = (f: ArtifactInfo | null) =>
        renderToStaticMarkup(
            <DensityProvider>
                <EveryoneFileSheet t={t} action={idle} file={f} onSend={noop} onMake={noop} onReplace={noop} onClose={noop} />
            </DensityProvider>,
        );
    const shared = (exists: boolean): ArtifactInfo => ({
        ...file(null, { exists }),
        kind: 'shared_sbp',
        path: '/stage/1.shared.sbp',
    });

    it('is its date, Send… and Replace; the cost is said on the send sheet (OE-08)', () => {
        const html = render(shared(true));
        expect(html).not.toContain('MISSING:');
        expect(html).toContain('File for everyone');
        expect(html).toContain(`>${EN['pub.everyone.send_open']}<`);
        expect(html).toContain(`>${EN['pub.everyone.replace']}<`);
        // No line and no fold on this sheet.
        expect(html).not.toContain(EN['pub.send.everyone_line'].replace(/'/g, '&#x27;'));
        expect(html).not.toContain('data-button="everyone-what"');
        // "You can't cut off one person" is on the send sheet, where the
        // file leaves the phone, and on the replace confirm.
        expect(EN['pub.send.everyone_line']).toBe("Anyone with it can connect. You can't cut off one person.");
    });

    it('"Replace and send" opens Daal\'s send sheet, which says what the file costs (MUST KEEP 9, CR-4; wave 10 E3)', () => {
        const html = renderToStaticMarkup(
            <DensityProvider>
                <ReplaceEveryoneSheet t={t} action={idle} onConfirm={noop} onCancel={noop} />
            </DensityProvider>,
        );
        expect(html).not.toContain('MISSING:');
        const body = html.indexOf(EN['pub.artifacts.rotate.body']);
        const button = html.indexOf(`>${EN['pub.artifacts.rotate.confirm']}<`);
        expect(body).toBeGreaterThan(0);
        expect(button).toBeGreaterThan(0);
        // The cost line is on the send sheet that opens next, not repeated here.
        expect(html).not.toContain(EN['pub.send.everyone_line'].replace(/'/g, '&#x27;'));
        expect(pageSource).toContain('<ReplaceEveryoneSheet');
        expect(pageSource).toMatch(/<ReplaceEveryoneSheet[\s\S]{0,200}onConfirm=\{\(\) => void onRotateShared\(\)\}/);
        // The replace makes the file, then opens the everyone send sheet
        // (Share / QR / Copy / Save); it never calls the system share itself.
        const fn = pageSource.slice(pageSource.indexOf('const onRotateShared'), pageSource.indexOf('const onResendSbpx'));
        expect(fn).toContain("setSendFor('everyone')");
        expect(fn).not.toContain('shareInvite');
        expect(fn).toContain("ok: t('pub.fb.everyone_replaced')");
    });

    it('the New file and renew sheets send through Daal\'s own sheet, not the system share (wave 10 E3)', () => {
        const done = pageSource.slice(pageSource.indexOf('{rotateCredsDone && ('), pageSource.indexOf('data-testid="rotate-creds-done"'));
        expect(done).toContain('dataButton="rotate-creds-send"');
        expect(done).toContain('openSendFile(');
        expect(done).not.toContain('onResendSbpx');
        expect(pageSource).toMatch(/onOpen: \(id, path, label\) => openSendFile\(/);
        expect(pageSource).toMatch(/const openSendFile = [\s\S]{0,120}setSendFor\(/);
    });

    it('the refile rows send through Daal\'s own sheet too, and tick only on a way that worked (wave 11 E1)', () => {
        expect(pageSource).toMatch(/<RefileSheet[\s\S]{0,800}onSend=\{\(r, sent\) => openSendFile\(`refile\$\{r\.id\}`, r\.id, r\.path, r\.label, sent\)\}/);
        expect(refileSource).not.toContain('shareInviteSbpx');
        expect(refileSource).not.toContain('QrSendSheet');
        // The send sheet hands its ways the tick, and forgets it on close.
        expect(pageSource).toContain('personWays(sendFor, sendSent?.fn)');
        expect(pageSource).toMatch(/setSendFor\(null\);\s*setSendSent\(null\);/);
        // Each way ticks only when it worked; the code ticks when closed.
        const ways = pageSource.slice(pageSource.indexOf('const personWays = '), pageSource.indexOf('const openSendFile = '));
        expect(ways).toContain('void onResendSbpx(path, p.label).then(tick)');
        expect(ways).toContain('void onCopyPerson(id).then(tick)');
        expect(ways).toContain('void onSaveSbpx(path, p.label).then(tick)');
        expect(ways).toContain('onShown: sent');
        expect(ways).toMatch(/if \(ok\) sent\?\.\(\)/);
        expect(pageSource).toMatch(/qrSend\.onShown\?\.\(\);\s*setQrSend\(null\);/);
        for (const fn of ['onResendSbpx', 'onCopyPerson', 'onSaveSbpx']) {
            const body = pageSource.slice(pageSource.indexOf(`const ${fn} = useCallback(`));
            expect(body.slice(0, 900)).toContain('return r.ok;');
        }
    });

    it('the address and rebuild sheets count the people listed now, not the row read before an add (wave 10 E2)', () => {
        expect(pageSource).not.toContain('operator?.live_recipient_count ?? 0}');
        expect(pageSource).toMatch(/<AddressSwap[\s\S]{0,800}liveRecipients=\{peopleNow\}/);
        expect(pageSource).toMatch(/<RelayRebuild[\s\S]{0,800}liveRecipients=\{peopleNow\}/);
        expect(pageSource).toContain('const peopleNow = recipientsRead ? liveRecipientCount');
    });

    it("the wizard's \"Rebuild <relay>\" opens the Danger zone on \"Same place\" (server visibility §6.5)", () => {
        expect(pageSource).toMatch(/dataButton="danger-zone"\s*defaultOpen=\{rebuild === 'same'\}/);
        expect(pageSource).toMatch(/<RelayRebuild[\s\S]{0,2000}startMode=\{rebuild === 'same' && operator \? 'L2' : undefined\}/);
        expect(pageSource).toMatch(/onStartClosed=\{onRebuildShown\}/);
        const pp = publisherPageSource;
        expect(pp).toMatch(/onRebuildRelay=\{\(relayId\) => \{[\s\S]{0,200}k: 'relay', operatorId: relayId, rebuild: 'same'/);
        expect(pp).toMatch(/rebuild=\{view\.rebuild\}/);
    });

    it('"Give a new file": the result says the file exists when it was made, and the old title when not (PV-18)', () => {
        expect(EN['pub.recipients.rotate.done.made']).toBe('New file for {name}');
        expect(EN['pub.recipients.rotate.done.title']).toBe('{name} needs a new file');
        expect(pageSource).toMatch(
            /rotateCredsDone\.sbpx_path\s*\?\s*'pub\.recipients\.rotate\.done\.made'\s*:\s*'pub\.recipients\.rotate\.done\.title'/,
        );
        // The not-made path keeps its red line.
        expect(pageSource).toMatch(/!rotateCredsDone\.sbpx_path && \([\s\S]{0,200}pub\.recipients\.rotate\.done\.nofile/);
    });

    it('the header badge is drawn in every notice state, the gone panel too (PV-08)', () => {
        expect(pageSource).toContain('badge={headerLook ? <RelayBadge');
        expect(pageSource).not.toContain("notice !== 'gone' ? <RelayBadge");
    });

    it('offers to make it when it is missing, and not to replace what is not there', () => {
        const html = render(shared(false));
        expect(html).toContain('Make the file');
        expect(html).not.toContain(EN['pub.everyone.send_open']);
        expect(html).not.toContain(EN['pub.everyone.replace']);
    });
});

describe('the page as it first appears', () => {
    // Static render = the page before anything is tapped: closed
    // sections closed, no sheet open. (Effects do not run, so no
    // command is called.)
    const render = async (cat: Record<string, string>) => {
        const { default: Page } = await import('./PublisherRecipientsPage');
        const { DensityProvider } = await import('../design/DensityProvider');
        return renderToStaticMarkup(
            <DensityProvider>
                <Page t={(k) => cat[k] ?? EN[k] ?? `MISSING:${k}`} operatorId={7} onBack={noop} />
            </DensityProvider>,
        );
    };

    it.each([
        ['en', EN],
        ['fa', FA],
    ] as const)('%s: People, Details, Danger zone in order; nothing from behind a tap', async (_l, cat) => {
        const html = await render(cat);
        expect(html).not.toContain('MISSING:');
        const at = ['pub.people.title', 'pub.details.title', 'pub.danger.title'].map((k) => html.indexOf(`>${cat[k]}<`));
        expect(at.every((i) => i > 0)).toBe(true);
        expect([...at].sort((a, b) => a - b)).toEqual(at);
        // No "One file for everyone" or "Keep it working" section.
        expect(html.includes(cat['pub.send.everyone_line'].slice(0, 30).replace(/'/g, '&#x27;'))).toBe(false);
        // Closed sections show none of their rows.
        for (const k of [
            'pub.danger.address.body',
            'pub.danger.rotate_tls.body',
            'pub.danger.decommission.title',
            'pub.fresh.pack_url.body',
            'pub.fresh.privacy.body',
            'pub.details.signed_file',
            'pub.details.compare',
        ]) {
            expect(html.includes(cat[k].slice(0, 40).replace(/'/g, '&#x27;')), k).toBe(false);
        }
        expect((html.match(/aria-expanded="false"/g) ?? []).length).toBeGreaterThanOrEqual(2);
        // The only "add" on the default page adds a person.
        expect(html).toContain(`aria-label="${cat['pub.people.add']}"`);
        expect(html.includes(cat['pub.fresh.add.title'])).toBe(false);
    });
});

// Repair pass: the result sheets and the opened "Keep it working"
// section still spoke the old page's language — "the everyone pack",
// "Rebuild", "the list above", "this computer" — none of which is on
// the reorganised page.
describe('what the sheets tell the publisher to press exists on the page', () => {
    // CALM-TEXT: the rebuild result has one line and the button "New
    // files for everyone"; the hand-delivery paragraphs are gone. The
    // disguise result names the one-person action by its words.
    it('names the buttons by the words on them, in both languages', () => {
        for (const k of ['pub.danger.rebuild.done.by_hand', 'pub.danger.rebuild.done.by_hand_fresh', 'pub.danger.rebuild.confirm.by_hand_fresh']) {
            expect(EN[k], k).toBeUndefined();
        }
        expect(rebuildSource).toContain("t('pub.renew.after_rebuild')");
        expect(rebuildSource).toContain("t('pub.renew.action')");
        // CALM-TEXT 2 (D6): the disguise result says the count, not a
        // menu label; the People list is right behind the sheet.
        expect(EN['pub.danger.rotate_tls.done.verdict.everyone']).toBe('{count} people need a new file to connect.');
        expect(EN['pub.danger.rotate_tls.done.verdict.everyone']).not.toMatch(/[“”"]/);
        // CALM-TEXT (recipient-add I3): the stopped code names no button
        // by its label any more; it says the step ("make it first"), and
        // the card's own "Make the file" is the button.
        expect(EN['qr.send.error.body']).toBe('If there is no file for everyone yet, make it first.');
        expect(EN['qr.send.error.body']).not.toMatch(/[“”"]/);
    });
    it('no string still says "everyone pack", "rebuild" a file, or "this computer"', () => {
        for (const [k, v] of Object.entries(EN)) {
            if (!/^(pub\.|qr\.send\.)/.test(k)) continue;
            expect(v, k).not.toMatch(/everyone pack/i);
        }
        for (const k of ['pub.danger.rotate_tls.done.local_files', 'pub.danger.address.confirm.no_self_heal'].filter((k) => EN[k] !== undefined)) {
            expect(EN[k], k).not.toMatch(/\brebuild\b/i);
            expect(EN[k], k).not.toMatch(/list above|this computer|on this screen/i);
        }
        for (const [k, v] of Object.entries(FA)) {
            if (!/^(pub\.|qr\.send\.)/.test(k)) continue;
            expect(v, k).not.toContain('بستهٔ همگانی');
        }
        expect(FA['pub.danger.rotate_tls.done.local_files']).not.toContain('رایانه');
    });
    it('the "needs new files" pill is gone from the page by default (H-25)', () => {
        expect(freshSource.includes('pub.fresh.pill')).toBe(false);
        expect(pageSource.includes('pub.fresh.pill')).toBe(false);
    });
    it('"Keep it working" says each thing once and keeps the long explanation behind a tap', () => {
        // CALM-TEXT: no "What is this?", no second fold, no paragraph
        // about what an update address is.
        expect(freshSource).not.toContain("t('pub.what')");
        expect(freshSource).not.toMatch(/pub\.fresh\.(none|single|pack_url\.what)/);
        // The download address: one sentence, the floor-7 one.
        for (const cat of [EN, FA]) {
            expect((cat['pub.fresh.pack_url.body'].match(/[.؟!]/g) ?? []).length).toBeLessThanOrEqual(2);
        }
        expect(EN['pub.fresh.pack_url.body']).toMatch(/never a person's/);
        // After a failed re-sign the one red line says the state; the old
        // step paragraph is gone, one short step line follows (PV-03).
        expect(EN['pub.danger.rotate_tls.done.sign_failed.next']).toBeUndefined();
        expect(EN['pub.danger.rotate_tls.done.step']).toBe('Give each person a new file.');
        expect(EN['pub.danger.rotate_tls.done.verdict.sign_failed']).toBe('People may need a new file to connect.');
        expect(FA['pub.danger.rotate_tls.done.verdict.sign_failed']).toBeTruthy();
    });
});

describe('the publish result names every blocked reason (§6.1 B6)', () => {
    it('one English sentence for each blocked_reason the app can return', () => {
        // A reason with a step has its line; the others stand on the
        // title alone («Send» is the retry) and the word is in Details.
        for (const r of ['no_signed_pack', 'no_pack_url', 'too_few_providers', 'pack_too_big', 'signed_pack_changed']) {
            expect(EN[`pub.fresh.blocked.${r}`], r).toBeTruthy();
        }
        expect(EN['pub.fresh.blocked.sign_failed']).toBeUndefined();
        // The blocked line is built from the word the app returns.
        expect(freshSource).toContain('`pub.fresh.blocked.${report.blocked_reason}`');
    });

    it('a run that signed only the GitHub note is not «0 of 0 accepted it»', async () => {
        const { noteOnly } = await import('./FreshnessPanel');
        const base = { results: [], succeeded: 0, min_mirrors: 0, sequence: 5, not_after: '', blocked_reason: '' };
        expect(noteOnly({ ...base, note_signed: true, note_sign_code: '', mirrors_skipped: 'no_pack_url' })).toBe(true);
        // An older app sends none of the new members: the old reading stays.
        expect(noteOnly(base)).toBe(false);
        expect(noteOnly({ ...base, blocked_reason: 'sign_failed', note_signed: false })).toBe(false);
        const one = { endpoint_id: 1, kind: 'r2', url: 'https://x.example/d', ok: true, detail: '' };
        expect(noteOnly({ ...base, results: [one], succeeded: 1, min_mirrors: 1, note_signed: true })).toBe(false);
        expect(freshSource).toContain("t('pub.fresh.result.note_only')");
    });

    it('a note-only result says the note was signed, and nothing a blocked run says', async () => {
        const { PublishReportRows } = await import('./FreshnessPanel');
        const base = { results: [], succeeded: 0, min_mirrors: 0, sequence: 5, not_after: '', blocked_reason: '' };
        for (const skipped of ['no_pack_url', 'too_few_providers']) {
            const html = renderToStaticMarkup(
                <DensityProvider>
                    <PublishReportRows t={t} report={{ ...base, note_signed: true, note_sign_code: '', mirrors_skipped: skipped }} />
                </DensityProvider>,
            );
            expect(html, skipped).toContain(EN['pub.fresh.result.note_only']);
            // The step (CALM-TEXT: the blocked step is now true for a
            // notes-only document too), never the blocked title.
            expect(html, skipped).toContain(EN[`pub.fresh.blocked.${skipped}`]);
            expect(html, skipped).not.toContain(EN['pub.fresh.blocked.title']);
            expect(html, skipped).not.toContain('MISSING:');
        }
        // The result is said once, on the card: no banner repeats it.
        expect(freshSource).not.toContain("action.report('fresh:publish'");
    });

    it('a failed note signing over refused addresses promises nothing (no «mirror», no «people can get it»)', async () => {
        const { PublishReportRows } = await import('./FreshnessPanel');
        const refused = { endpoint_id: 1, kind: 'r2', url: 'https://x.example/d', ok: false, detail: 'HTTP 403' };
        const html = renderToStaticMarkup(
            <DensityProvider>
                <PublishReportRows
                    t={t}
                    report={{ results: [refused, { ...refused, endpoint_id: 2 }], succeeded: 0, min_mirrors: 2, sequence: 5, not_after: '', blocked_reason: '', note_signed: false, note_sign_code: 'io', mirrors_skipped: '' }}
                />
            </DensityProvider>,
        );
        expect(html).toContain(EN['pub.fresh.result.note_failed']);
        for (const k of ['pub.fresh.result.note_only', 'pub.fresh.result.note_failed']) {
            expect(EN[k], k).not.toMatch(/mirror/i);
        }
        expect(FA['pub.fresh.result.note_failed']).not.toContain('می‌توانند');
    });
});

describe('the Accounts summary on the publisher page', () => {
    it('names Google when the Google account is connected', async () => {
        const { connectedAccountNames } = await import('./RelayListPage');
        const t = (k: string) => (k === 'wiz.provider.hetzner.label' ? 'Hetzner Cloud' : k);
        const all = { hetzner: true, cloudflare: { connected: true }, google: { connected: true } };
        expect(connectedAccountNames(all, t)).toEqual(['Hetzner Cloud', 'Cloudflare', 'Google']);
        expect(connectedAccountNames({ ...all, google: { connected: false } }, t)).toEqual(['Hetzner Cloud', 'Cloudflare']);
        expect(connectedAccountNames({ hetzner: false, cloudflare: { connected: false }, google: { connected: true } }, t)).toEqual(['Google']);
    });

    it('names GitHub when the GitHub account is connected (TOUCH-1)', async () => {
        const { connectedAccountNames } = await import('./RelayListPage');
        const t = (k: string) => (k === 'wiz.provider.hetzner.label' ? 'Hetzner Cloud' : k);
        const all = {
            hetzner: true,
            cloudflare: { connected: true },
            google: { connected: true },
            github: { connected: true },
        };
        expect(connectedAccountNames(all, t)).toEqual(['Hetzner Cloud', 'Cloudflare', 'Google', 'GitHub']);
        expect(connectedAccountNames({ ...all, github: { connected: false } }, t)).toEqual(['Hetzner Cloud', 'Cloudflare', 'Google']);
        expect(
            connectedAccountNames({ hetzner: false, cloudflare: { connected: false }, google: { connected: false }, github: { connected: true } }, t),
        ).toEqual(['GitHub']);
    });
});

describe('the publish that signed only the note (L8, S-10, S-11, S-15)', () => {
    const base = { results: [], succeeded: 0, min_mirrors: 0, sequence: 5, not_after: '', blocked_reason: '' };
    // The markup escapes apostrophes; compare text.
    const render = async (report: Record<string, unknown>, extra: { noAddress?: boolean; noteWritten?: boolean | null } = {}) => {
        const { PublishReportRows } = await import('./FreshnessPanel');
        return renderToStaticMarkup(
            <DensityProvider>
                <PublishReportRows t={t} report={{ ...base, ...report } as never} {...extra} />
            </DensityProvider>,
        )
            .replace(/&#x27;/g, "'")
            .replace(/&quot;/g, '"')
            .replace(/&amp;/g, '&');
    };

    it('a relay with no refresh address: a written note is the good result, not «no refresh address was updated»', async () => {
        const html = await render({ note_signed: true, note_sign_code: '', mirrors_skipped: 'no_pack_url' }, { noAddress: true, noteWritten: true });
        expect(html).toContain(EN['pub.fresh.result.note_written']);
        expect(html).not.toContain(EN['pub.fresh.result.note_only']);
        expect(freshSource).toContain("noteWritten ? 'pub.fresh.result.note_written' : 'pub.fresh.result.note_not_written'");
    });

    it('a relay with no refresh address whose note was not confirmed written says so', async () => {
        for (const w of [false, null]) {
            const html = await render({ note_signed: true, note_sign_code: '', mirrors_skipped: 'no_pack_url' }, { noAddress: true, noteWritten: w });
            expect(html, String(w)).toContain(EN['pub.fresh.result.note_not_written']);
            expect(html, String(w)).not.toContain(EN['pub.fresh.result.note_written']);
        }
    });

    it('a relay with refresh addresses that updated none: red, with what stopped it and the next step', async () => {
        const html = await render({ note_signed: true, note_sign_code: '', mirrors_skipped: 'no_pack_url' }, { noAddress: false, noteWritten: true });
        expect(html).toContain(EN['pub.fresh.result.note_only']);
        expect(html).toContain(EN['pub.fresh.blocked.no_pack_url']);
        const html2 = await render({ note_signed: true, note_sign_code: '', mirrors_skipped: 'too_few_providers' });
        expect(html2).toContain(EN['pub.fresh.blocked.too_few_providers']);
    });

    it('pack_missing is never «try again in a little while»; helper_too_old says update (S-11)', async () => {
        const { blockedKey } = await import('./FreshnessPanel');
        expect(blockedKey({ ...base, blocked_reason: 'sign_failed', note_sign_code: 'pack_missing' } as never)).toBe('pub.addons.gittag.pack_missing');
        // Any other code: the title alone, «Send» is the retry.
        expect(blockedKey({ ...base, blocked_reason: 'sign_failed', note_sign_code: 'io' } as never)).toBeNull();
        // A changed file: «Send» fails the same way again, so the state
        // line is in view under «Nothing sent» (floor 3, review PV-05).
        // It names no restore: a backup rolls back the whole phone and
        // may put back an older file (review RR-02).
        expect(blockedKey({ ...base, blocked_reason: 'signed_pack_changed', note_sign_code: '' } as never)).toBe('pub.fresh.blocked.signed_pack_changed');
        const changed = await render({ blocked_reason: 'signed_pack_changed', note_signed: false, note_sign_code: '', mirrors_skipped: '' });
        expect(changed).toContain(EN['pub.fresh.blocked.title']);
        expect(changed).toContain(EN['pub.fresh.blocked.signed_pack_changed']);
        expect(EN['pub.fresh.blocked.signed_pack_changed']).not.toMatch(/restore|backup/i);
        expect(changed).not.toContain(EN['pub.addons.gittag.pack_missing']);
        const io = await render({ blocked_reason: 'sign_failed', note_signed: false, note_sign_code: 'io', mirrors_skipped: '' });
        expect(io).toContain(EN['pub.fresh.blocked.title']);
        expect(io).not.toContain(EN['pub.addons.gittag.pack_missing']);
        const html = await render({ blocked_reason: 'sign_failed', note_signed: false, note_sign_code: 'pack_missing', mirrors_skipped: '' });
        expect(html).toContain(EN['pub.addons.gittag.pack_missing']);
        const refused = { endpoint_id: 1, kind: 'r2', url: 'https://x.example/d', ok: true, detail: '' };
        for (const [code, key] of [['pack_missing', 'pub.addons.gittag.pack_missing'], ['helper_too_old', 'pub.addons.err.E_DEPLOY_TOO_OLD']]) {
            const h = await render({ results: [refused, { ...refused, endpoint_id: 2 }], succeeded: 2, min_mirrors: 2, note_signed: false, note_sign_code: code, mirrors_skipped: '' });
            expect(h, code).toContain(EN['pub.fresh.result.note_failed']);
            expect(h, code).toContain(EN[key]);
        }
    });

    it('a send that went out: one state line with its count, no row per company (CALM-TEXT 2)', async () => {
        const one = { endpoint_id: 1, kind: 'r2', url: 'https://x.example/d', ok: true, detail: '' };
        const two = { ...one, endpoint_id: 2, kind: 'ghpages', ok: false, detail: 'HTTP 403' };
        const ok = await render({ results: [one, { ...one, endpoint_id: 3 }], succeeded: 2, min_mirrors: 2, note_signed: true, note_sign_code: '', mirrors_skipped: '' });
        expect(ok).toContain(EN['pub.fresh.result.ok']);
        expect(ok).toContain('2/2');
        const few = await render({ results: [one, two], succeeded: 1, min_mirrors: 2, note_signed: true, note_sign_code: '', mirrors_skipped: '' });
        expect(few).toContain(EN['pub.fresh.result.degraded']);
        expect(few).toContain('1/2');
        // Each company's result is its address row's chip after the
        // reload; its own words are in the page's Details.
        for (const h of [ok, few]) {
            expect(h).not.toContain('x.example');
            expect(h).not.toContain(EN['pub.fresh.provider.r2']);
        }
        // The result is the send row's state, not a card of its own.
        expect(freshSource).toContain('{report && (\n');
        expect(freshSource).toContain('{report && !sendRow && (');
    });

    it('the Google channel is not called GitHub Pages and has no remove button here (S-15)', async () => {
        const { providerKey } = await import('./FreshnessPanel');
        expect(providerKey('appsscript')).toBe('pub.addons.google.title');
        expect(providerKey('r2')).toBe('pub.fresh.provider.r2');
        expect(providerKey('ghpages')).toBe('pub.fresh.provider.ghpages');
        expect(freshSource).toContain("ep.kind === 'appsscript' ? undefined");
        // With Google alone the send row names no download address.
        expect(freshSource).toContain("!(report && ADDRESS_STEPS.has(reportStepKey(report, noAddress) ?? ''))");
        expect(freshSource).toMatch(/enough &&\s+!googleOnly &&/);
        expect(freshSource).toContain("{sendStep && <span data-testid=\"keep-send-step\">{t('pub.fresh.publish.body')}</span>}");
    });
});

