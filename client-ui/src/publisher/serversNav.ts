// serversNav — "open the Servers page" from deep inside a sheet (the
// note after a delete that found another Daal server with this relay's
// name), without threading a callback through every card and sheet.
// PublisherPage provides it; with no provider the button is not drawn.

import { createContext, useContext } from 'react';

export const OpenServersContext = createContext<(() => void) | null>(null);

/** The function that opens the Servers page, or null where none is wired. */
export function useOpenServers(): (() => void) | null {
    return useContext(OpenServersContext);
}
