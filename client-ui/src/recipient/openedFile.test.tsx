// A file handed to Daal by Android (spec G.1, this wave): the shell's
// take_opened_file on start, the "daal://opened-file" event while Daal
// runs, and one page — the newest mounted — receives each file. An
// older shell has neither: nothing happens, and nothing breaks.
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { createRig, type Rig } from '../test/rig';

let opened: string | null = '/staging/from-telegram.sbpx';
let commandExists = true;
let emit: ((e: { payload: unknown }) => void) | null = null;
const released: string[] = [];

vi.mock('@tauri-apps/api/core', () => ({
    invoke: async (cmd: string, args?: { path?: string }) => {
        if (cmd === 'release_opened_file' && commandExists) {
            released.push(String(args?.path));
            return true;
        }
        if (cmd !== 'take_opened_file' || !commandExists) throw new Error(`unknown command ${cmd}`);
        const p = opened;
        opened = null;
        return p;
    },
}));
vi.mock('@tauri-apps/api/event', () => ({
    listen: async (name: string, cb: (e: { payload: unknown }) => void) => {
        if (name === 'daal://opened-file') emit = cb;
        return () => {};
    },
}));

const React = await import('react');
const { useOpenedFile, useReleaseOpenedFile, releaseOpenedFile, _deliverOpenedFile, _resetOpenedFile } = await import(
    './openedFile'
);

let rig: Rig;
beforeAll(() => {
    rig = createRig();
});
afterEach(async () => {
    await rig.unmountAll();
});

function Probe({ name, got }: { name: string; got: string[] }) {
    useOpenedFile((p) => got.push(`${name}:${p}`));
    return <div />;
}

describe('a staged file is removed once the page is done with it (UX-16)', () => {
    function Showing({ path }: { path: string | undefined }) {
        useReleaseOpenedFile(path);
        return <div />;
    }
    it('closing the sheet, another file, or leaving the page each release the file shown', async () => {
        released.length = 0;
        const holder: { set: (p: string | undefined) => void } = { set: () => {} };
        function Page() {
            const [p, setP] = React.useState<string | undefined>('/staging/opened/opened-a1.sbpx');
            holder.set = setP;
            return <Showing path={p} />;
        }
        const m = await rig.mount(<Page />);
        expect(released).toEqual([]);
        // The same file shown again (a fresh sheet on it) keeps it.
        await React.act(async () => holder.set('/staging/opened/opened-a1.sbpx'));
        expect(released).toEqual([]);
        // Another file takes its place.
        await React.act(async () => holder.set('/staging/opened/opened-b2.sbp'));
        expect(released).toEqual(['/staging/opened/opened-a1.sbpx']);
        // The sheet closes.
        await React.act(async () => holder.set(undefined));
        expect(released).toEqual(['/staging/opened/opened-a1.sbpx', '/staging/opened/opened-b2.sbp']);
        // The page goes away while showing one.
        await React.act(async () => holder.set('/staging/opened/opened-c3.sbp'));
        await m.unmount();
        expect(released).toEqual([
            '/staging/opened/opened-a1.sbpx',
            '/staging/opened/opened-b2.sbp',
            '/staging/opened/opened-c3.sbp',
        ]);
    });
    it('an older shell without the command: nothing breaks', async () => {
        commandExists = false;
        expect(() => releaseOpenedFile('/staging/opened/x.sbp')).not.toThrow();
        await rig.settle(2);
        commandExists = true;
    });
});

describe('files handed to Daal', () => {
    it('the file Daal was opened with goes to the page, once; then the event brings the next', async () => {
        const got: string[] = [];
        await rig.mount(<Probe name="home" got={got} />);
        await rig.settle(6);
        expect(got).toEqual(['home:/staging/from-telegram.sbpx']);
        expect(emit).toBeTruthy();
        await React.act(async () => emit!({ payload: { path: '/staging/second.sbp' } }));
        expect(got).toEqual(['home:/staging/from-telegram.sbpx', 'home:/staging/second.sbp']);
    });

    it('only the newest mounted page receives it; a file with nobody listening waits', async () => {
        _resetOpenedFile();
        _deliverOpenedFile('/staging/early.sbp');
        const home: string[] = [];
        const files: string[] = [];
        await rig.mount(<Probe name="home" got={home} />);
        expect(home).toEqual(['home:/staging/early.sbp']);
        const second = await rig.mount(<Probe name="files" got={files} />);
        await React.act(async () => _deliverOpenedFile('/staging/late.sbp'));
        expect(files).toEqual(['files:/staging/late.sbp']);
        expect(home).toEqual(['home:/staging/early.sbp']);
        await second.unmount();
        await React.act(async () => _deliverOpenedFile('/staging/last.sbp'));
        expect(home).toEqual(['home:/staging/early.sbp', 'home:/staging/last.sbp']);
    });

    it('a file arriving while the add sheet is mid-way (a scan, a trust question) waits until the sheet closes', async () => {
        _resetOpenedFile();
        const { useOpenedFileSheet } = await import('./openedFile');
        const opened: string[] = [];
        let api: ReturnType<typeof useOpenedFileSheet> | null = null;
        function Page() {
            const [open, setOpen] = React.useState(false);
            api = useOpenedFileSheet(open, (p) => {
                opened.push(p);
                setOpen(true);
            });
            return <div />;
        }
        await rig.mount(<Page />);
        await React.act(async () => _deliverOpenedFile('/staging/first.sbp'));
        expect(opened).toEqual(['/staging/first.sbp']);
        // The sheet is now holding scanned blocks, or asking the trust question.
        api!.setInProgress(true);
        await React.act(async () => _deliverOpenedFile('/staging/second.sbp'));
        expect(opened).toEqual(['/staging/first.sbp']);
        // Closing it opens the one that waited.
        await React.act(async () => api!.closed());
        expect(opened).toEqual(['/staging/first.sbp', '/staging/second.sbp']);
        // On its three choices (not in progress) a new file replaces it at once.
        api!.setInProgress(false);
        await React.act(async () => _deliverOpenedFile('/staging/third.sbp'));
        expect(opened).toEqual(['/staging/first.sbp', '/staging/second.sbp', '/staging/third.sbp']);
    });

    it('files still waiting when the page goes away are released (RELEASE-UNMOUNT-TEST)', async () => {
        _resetOpenedFile();
        released.length = 0;
        const { useOpenedFileSheet } = await import('./openedFile');
        let api: ReturnType<typeof useOpenedFileSheet> | null = null;
        const shown: string[] = [];
        function Page() {
            api = useOpenedFileSheet(true, (p) => shown.push(p));
            return <div />;
        }
        const m = await rig.mount(<Page />);
        await React.act(async () => _deliverOpenedFile('/staging/opened/shown.sbp'));
        api!.setInProgress(true);
        await React.act(async () => _deliverOpenedFile('/staging/opened/wait-1.sbp'));
        await React.act(async () => _deliverOpenedFile('/staging/opened/wait-2.sbpx'));
        expect(shown).toEqual(['/staging/opened/shown.sbp']);
        expect(released).toEqual([]);
        await m.unmount();
        await rig.settle();
        // The two nobody will show; the one on screen is its page's to release.
        expect(released).toEqual(['/staging/opened/wait-1.sbp', '/staging/opened/wait-2.sbpx']);
    });

    it('an older shell without the command or the event: nothing arrives, nothing throws', async () => {
        vi.resetModules();
        commandExists = false;
        const fresh = await import('./openedFile');
        const got: string[] = [];
        function P() {
            fresh.useOpenedFile((p) => got.push(p));
            return <div />;
        }
        await rig.mount(<P />);
        await rig.settle(6);
        expect(got).toEqual([]);
    });
});
