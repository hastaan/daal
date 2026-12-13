// EveryoneFileSheet — the one file that works for anybody (spec C7.4).
//
// It used to be a whole section of the relay page, a second answer to
// "how do I give my family access?" right under People, with its own
// four buttons (H-23). A non-technical publisher could not choose
// between the two. People is now the one path; this file is opened from
// the relay's ⋯ ("File for everyone…") or from its own row in People
// once it exists. Its cost ("You can't cut off one person.") is said on
// the send sheet, where the file leaves the phone; the replace confirm
// says what replacing does to everyone (CALM-TEXT OE-08).

import type { ArtifactInfo } from './wizardCommands';
import { Badge, Button, Sheet } from '../design/primitives';
import { formatDate } from '../lib/format';
import { ActionButton } from './useAction';
import type { ActionState } from './useAction';
import { useLocale } from './ui';

interface Props {
    t: (k: string) => string;
    action: ActionState;
    /** The everyone file, or null while the list has not loaded. */
    file: ArtifactInfo | null;
    /** Open the send sheet for the everyone file. */
    onSend: () => void;
    /** Opens the "make it" confirm. Making it cancels any copy already
     *  handed out, so it is never a one-tap action. */
    onMake: () => void;
    /** Opens the "replace it" confirm. */
    onReplace: () => void;
    onClose: () => void;
}

export function EveryoneFileSheet({ t, action, file, onSend, onMake, onReplace, onClose }: Props) {
    const locale = useLocale();
    const exists = file?.exists === true;
    // The row in People says "Needs a new file" (wave 10 E4); the sheet
    // says the same and puts Replace first, as a person's row does:
    // a file the relay has moved away from is not one to send.
    const behind = exists && file?.file_behind === true;
    const busy = action.busy !== null;
    return (
        <Sheet title={t('pub.everyone.title')} width={480} onClose={onClose}>
            <div style={{ display: 'grid', gap: 14 }} data-testid="everyone-sheet">
                {exists ? (
                    <>
                        {behind ? (
                            <div>
                                <Badge tone="warn">{t('pub.people.badge.needs_new_file')}</Badge>
                            </div>
                        ) : (
                            file!.modified_at_unix > 0 && (
                                <div>
                                    <Badge tone="neutral" icon="check">
                                        {t('pub.everyone.made').replace('{date}', formatDate(locale, file!.modified_at_unix))}
                                    </Badge>
                                </div>
                            )
                        )}
                        <div style={{ display: 'grid', gap: 4, justifyItems: 'start' }}>
                            {behind ? (
                                <Button leading="refresh" disabled={busy} onClick={onReplace} dataButton="everyone-replace">
                                    {t('pub.everyone.replace')}
                                </Button>
                            ) : (
                                <>
                                    <Button leading="share" disabled={busy} onClick={onSend} dataButton="everyone-send">
                                        {t('pub.everyone.send_open')}
                                    </Button>
                                    <Button variant="link" disabled={busy} onClick={onReplace} dataButton="everyone-replace">
                                        {t('pub.everyone.replace')}
                                    </Button>
                                </>
                            )}
                        </div>
                    </>
                ) : (
                    <div>
                        <ActionButton
                            action={action}
                            k="everyone:make"
                            busyLabel={t('pub.artifacts.building')}
                            onClick={onMake}
                            dataButton="everyone-make"
                        >
                            {t('pub.everyone.make')}
                        </ActionButton>
                    </div>
                )}
            </div>
        </Sheet>
    );
}

/** "Replace the file for everyone?" Its button makes the new file and
 *  then opens Daal's send sheet for it (wave 10 E3), which says the cost
 *  of a shared file (CR-4, MUST KEEP 9), so this sheet does not repeat
 *  it. */
export function ReplaceEveryoneSheet({
    t,
    action,
    onConfirm,
    onCancel,
}: {
    t: (k: string) => string;
    action: ActionState;
    onConfirm: () => void;
    onCancel: () => void;
}) {
    return (
        <Sheet
            title={t('pub.artifacts.rotate.title')}
            onClose={() => {
                if (action.busy === null) onCancel();
            }}
            width={480}
            footer={
                <span style={{ display: 'inline-flex', gap: 8 }}>
                    <Button variant="ghost" onClick={onCancel} disabled={action.busy !== null}>
                        {t('common.cancel')}
                    </Button>
                    <ActionButton
                        action={action}
                        k="everyone:replace"
                        busyLabel={t('pub.artifacts.building')}
                        variant="danger"
                        onClick={onConfirm}
                        dataButton="everyone-replace-confirm"
                    >
                        {t('pub.artifacts.rotate.confirm')}
                    </ActionButton>
                </span>
            }
        >
            {/* Replacing re-mints the shared r0 user, so every copy
                already handed out stops working. */}
            <div style={{ display: 'grid', gap: 6 }} data-testid="everyone-replace-sheet">
                <div style={{ fontSize: 14, color: 'var(--fg)', lineHeight: 1.55 }}>
                    {t('pub.artifacts.rotate.body')}
                </div>
            </div>
        </Sheet>
    );
}
