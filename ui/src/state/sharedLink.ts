// Opening a shared link (lib/shareLink.ts): point this tab at the workspace
// the link names before anything is fetched.
//
// main.tsx runs this ahead of the first render because every request, and
// the event socket, reads the selected workspace; resolving it any later
// would load the page from the wrong one first. A URL with no ?workspace=
// returns at once without a request, so ordinary loads are unaffected.
import { create } from 'zustand';
import { workspacesApi } from '../api/client';
import { activeWorkspace, WORKSPACE_PARAM } from '../lib/shareLink';
import { useWorkspace } from './workspace';

/** Why the link's workspace could not be opened; SharedLinkBanner says so. */
export interface SharedLinkProblem {
  workspace: string;
  reason: 'missing' | 'ambiguous' | 'unavailable';
  detail?: string;
}

export const useSharedLink = create<{ problem: SharedLinkProblem | null; dismiss: () => void }>((set) => ({
  problem: null,
  dismiss: () => set({ problem: null }),
}));

function withTimeout<T>(p: Promise<T>, ms: number): Promise<T> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error('timed out')), ms);
    p.then(resolve, reject).finally(() => clearTimeout(timer));
  });
}

// Once applied, the param has to go: the workspace picker switches by
// selecting and then reloading, and a param left behind would undo it.
function dropParam(): void {
  const url = new URL(window.location.href);
  url.searchParams.delete(WORKSPACE_PARAM);
  window.history.replaceState(window.history.state, '', url.pathname + url.search + url.hash);
}

/** Never rejects, and gives up after timeoutMs so a slow daemon can't hold back the app. */
export async function openSharedLink(timeoutMs = 3000): Promise<void> {
  const name = new URLSearchParams(window.location.search).get(WORKSPACE_PARAM);
  if (!name) return;

  let list;
  try {
    list = await withTimeout(workspacesApi.list(), timeoutMs);
  } catch {
    // Not signed in yet, or no daemon: DaemonBanner explains either one. The
    // param stays, so the reload it asks for opens the link properly.
    return;
  }

  const { setList, select } = useWorkspace.getState();
  setList(list);
  const active = activeWorkspace(list, useWorkspace.getState().current);
  const matches = list.filter((w) => w.name === name);

  // Two workspaces can share a name. The one already open, then the
  // primary, is the obvious reading; past that, ask rather than guess.
  const target = matches.find((w) => w.dir === active?.dir) || matches.find((w) => w.primary) || (matches.length === 1 ? matches[0] : undefined);

  if (!target) {
    useSharedLink.setState({ problem: { workspace: name, reason: matches.length ? 'ambiguous' : 'missing' } });
    return;
  }
  if (target.error) {
    useSharedLink.setState({ problem: { workspace: name, reason: 'unavailable', detail: target.error } });
    return;
  }
  // "" for the primary, as the picker does. This tab only: following a link
  // is not a choice of where new tabs should open.
  if (target.dir !== active?.dir) select(target.primary ? '' : target.dir, { tabOnly: true });
  dropParam();
}
