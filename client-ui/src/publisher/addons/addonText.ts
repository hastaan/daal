// addonText.ts — what «More protection» says about each extra, as i18n
// keys (pub.addons.*), and every key the relay section and the Accounts
// page use (for the catalogue test).
//
// Each row is a title and its cost (CALM-TEXT: no line under the title).
// What a third party can see is said once, on that account's sheet in
// Accounts; what keeps billing is said in the one sentence that confirms
// turning a row off, where there is one.
// Daal decides the rest (always sealed, no plain fallback, ECH as the
// zone allows), so none of it is a choice or a word here.

import type { AddonKind, AddonRow } from './addonTypes';
import type { ServiceId } from './accounts';

export interface AddonCopy {
    kind: AddonKind;
    titleKey: string;
    costKey: string;
    /** The account the row needs first; none for the standby (it rents
     *  from the relay's own hosting account). */
    needs: Exclude<ServiceId, 'hetzner'> | null;
    /** The one sentence that confirms turning it off; none when nothing
     *  that costs money or that the person must do stays behind. */
    offKey?: string;
}

/** In the order the rows are shown: cheapest and simplest first. */
export const ADDON_COPY: readonly AddonCopy[] = [
    {
        kind: 'standby',
        titleKey: 'pub.addons.standby.title',
        costKey: 'pub.addons.standby.cost',
        needs: null,
        offKey: 'pub.addons.off.standby',
    },
    {
        kind: 'cdn',
        titleKey: 'pub.addons.cdn.title',
        costKey: 'pub.addons.cdn.cost',
        needs: 'cloudflare',
        offKey: 'pub.addons.off.cdn',
    },
    {
        kind: 'google',
        titleKey: 'pub.addons.google.title',
        costKey: 'pub.addons.google.cost',
        needs: 'google',
    },
    // The update notes (addon_notes.rs): where a person's app looks when
    // every ordinary update address is blocked.
    {
        kind: 'gittag',
        titleKey: 'pub.addons.gittag.title',
        costKey: 'pub.addons.gittag.cost',
        needs: 'github',
    },
    {
        kind: 'dnsnote',
        titleKey: 'pub.addons.dnsnote.title',
        costKey: 'pub.addons.dnsnote.cost',
        needs: 'cloudflare',
    },
];

/** The two note switches: they write on their own and say how it went. */
export const NOTE_KINDS: readonly AddonKind[] = ['gittag', 'dnsnote'];

/** The keys a note switch's status uses (its "new files" line is
 *  `pub.addons.notes.behind`; its button is the refile sheet's own name,
 *  `pub.refile.menu`). */
export function noteKeys(kind: AddonKind): string[] {
    return ['updated', 'retry'].map((k) => `pub.addons.${kind}.${k}`);
}

/** The live row for a kind: a promoted standby is the relay's address
 *  now, not the extra, so it does not turn the switch on. */
export function liveRow(rows: readonly AddonRow[], kind: AddonKind): AddonRow | null {
    return rows.find((r) => r.kind === kind && r.state !== 'promoted') ?? null;
}

/** Every key the relay section, its sheets and the Accounts page use. */
export function addonKeys(): string[] {
    const keys = new Set<string>([
        'pub.addons.title',
        'pub.addons.wizard.waiting',
        'pub.addons.state.running',
        'pub.addons.state.stopping',
        'pub.addons.state.on',
        'pub.addons.state.building',
        'pub.addons.state.removing',
        'pub.addons.try_again',
        'pub.addons.cancel',
        'pub.addons.close',
        'pub.addons.copy',
        'pub.addons.copied',
        'pub.addons.share',
        'pub.addons.off.title',
        'pub.addons.off.go',
        'pub.addons.billing.domain',
        'pub.addons.billing.address',
        'pub.addons.standby.key.show',
        'pub.addons.standby.key.title',
        'pub.addons.standby.key.where',
        'pub.addons.standby.unfinished.on',
        'pub.addons.standby.unfinished.off',
        'pub.addons.notes.behind',
        'pub.addons.notes.behind.one',
        'pub.addons.notes.behind.unsure',
        'pub.addons.needs.standby',
        'pub.addons.gittag.key_only',
        'pub.addons.gittag.refused',
        'pub.addons.dnsnote.refused',
        'pub.addons.notes.not_everyone',
        'pub.addons.standby.switch',
        'pub.addons.standby.switch.title',
        'pub.addons.standby.switch.body',
        'pub.addons.standby.switch.go',
        'pub.addons.standby.in_use',
        'pub.addons.cdn.name_hidden',
        'pub.addons.cdn.waits_person',
        ...ACCOUNT_KEYS,
    ]);
    for (const c of ADDON_COPY) {
        for (const k of [c.titleKey, c.costKey, c.offKey]) if (k) keys.add(k);
    }
    for (const k of NOTE_KINDS) for (const n of noteKeys(k)) keys.add(n);
    keys.add('pub.addons.gittag.repo_left');
    keys.add('pub.addons.gittag.repo_delete');
    return [...keys];
}

/** The Accounts page and its sheets. */
export const ACCOUNT_KEYS = [
    'pub.accounts.title',
    'pub.accounts.connected',
    'pub.accounts.connected_to',
    'pub.accounts.not_connected',
    'pub.accounts.connect',
    'pub.accounts.disconnect',
    'pub.accounts.done',
    'pub.accounts.group.hosting',
    'pub.accounts.group.extra',
    'pub.accounts.summary.start',
    'pub.accounts.summary.on',
    'pub.accounts.checking',
    'pub.accounts.hetzner.line',
    'pub.accounts.cloudflare.line',
    'pub.accounts.google.line',
    'pub.accounts.cf.step.1.action',
    'pub.accounts.cf.step.2',
    'pub.accounts.cf.step.2.action',
    'pub.accounts.cf.step.3.action',
    'pub.accounts.cf.key',
    'pub.accounts.cf.sees',
    'pub.accounts.cf.verdict.invalid',
    'pub.accounts.cf.verdict.no_zone',
    'pub.accounts.cf.verdict.zone_not_visible',
    'pub.accounts.cf.verdict.missing_permission',
    'pub.accounts.cf.verdict.refused',
    'pub.accounts.cf.pick',
    'pub.accounts.cf.broad',
    'pub.accounts.cf.perm.some',
    'pub.accounts.cf.perm.zone',
    'pub.accounts.cf.perm.dns',
    'pub.accounts.cf.perm.ssl',
    'pub.accounts.cf.perm.zone_settings',
    'pub.accounts.cf.perm.origin_rules',
    'pub.accounts.cf.perm.user_details',
    'pub.accounts.cf.perm.api_tokens',
    'pub.accounts.cf.perm.workers_routes',
    'pub.accounts.cf.perm.firewall',
    'pub.accounts.cf.perm.page_rules',
    'pub.accounts.cf.perm.workers_scripts',
    'pub.accounts.cf.perm.registrar',
    'pub.accounts.cf.perm.billing',
    'pub.accounts.cf.perm.members',
    'pub.accounts.google.step',
    'pub.accounts.google.step.action',
    'pub.accounts.google.warn',
    'pub.accounts.google.sign_in',
    'pub.accounts.google.unverified',
    'pub.accounts.google.api.open',
    'pub.accounts.google.hand.1.action',
    'pub.accounts.google.hand.2',
    'pub.accounts.google.hand.2.action',
    'pub.accounts.google.hand.3',
    'pub.accounts.google.hand.url',
    'pub.accounts.google.hand.secret',
    'pub.accounts.google.left',
    'pub.accounts.hz.step.2',
    'pub.accounts.hz.console',
    'pub.accounts.hz.refused',
    'pub.accounts.github.line',
    'pub.accounts.github.step.1',
    'pub.accounts.github.step.1.action',
    'pub.accounts.github.step.2',
    'pub.accounts.github.step.2.action',
    'pub.accounts.github.key',
    'pub.accounts.github.left',
    'pub.accounts.github.connected_as',
    'pub.accounts.github.expires',
    'pub.accounts.github.broad',
    'pub.accounts.github.verdict.invalid',
    'pub.accounts.github.verdict.missing_permission',
    'pub.accounts.github.verdict.owner_mismatch',
    'pub.accounts.github.verdict.rate_limited',
    'pub.accounts.github.perm.public_repo',
] as const;
