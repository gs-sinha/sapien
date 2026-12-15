// Links to a page that work on a teammate's machine, not only this one.
//
// Everyone runs their own daemon, so a link can't point at "my" Sapien; it
// has to mean the same thing in each person's. Three things differ per
// machine, and a copied address bar gets them wrong:
//   - the origin: this tab may be on 127.0.0.1, or on the random port the
//     daemon falls back to when 7717 is taken. `sapien ui` on a default
//     setup is always SHARE_ORIGIN, so links always use that.
//   - the workspace: the selection is per tab and stored as an absolute
//     path (state/workspace.ts). The link carries the workspace's name,
//     which is in the committed workspace file, and never the path.
//   - the session: each machine has its own token. Links never carry one.
import type { ItemTier, SavedExample, ShipStatus } from '../api/types';
import type { WorkspaceInfo } from '../state/workspace';

/** Where `sapien ui` opens by default: internal/cli's DefaultPort and ui.go's host. */
export const SHARE_ORIGIN = 'http://sapien.localhost:7717';

/** Names the workspace a shared link is about; read once at startup by state/sharedLink.ts. */
export const WORKSPACE_PARAM = 'workspace';

/** The workspace a selection means: the one named by `current`, or the daemon's primary for "". */
export function activeWorkspace(list: WorkspaceInfo[], current: string): WorkspaceInfo | undefined {
  return list.find((w) => w.dir === current) || list.find((w) => w.primary);
}

function shareUrl(path: string, workspace?: string, params: Record<string, string> = {}): string {
  const url = new URL(path, SHARE_ORIGIN);
  for (const [k, v] of Object.entries(params)) url.searchParams.set(k, v);
  if (workspace) url.searchParams.set(WORKSPACE_PARAM, workspace);
  return url.toString();
}

export function operationLink(operationId: string, workspace?: string): string {
  return shareUrl(`/ui/operations/${encodeURIComponent(operationId)}`, workspace);
}

export function tryLink(operationId: string, workspace?: string, exampleId?: string): string {
  return shareUrl(`/ui/try/${encodeURIComponent(operationId)}`, workspace, exampleId ? { example: exampleId } : {});
}

export function flowLink(id: string, workspace?: string): string {
  return shareUrl(`/ui/flows/${encodeURIComponent(id)}`, workspace);
}

export function exampleLink(id: string, workspace?: string): string {
  return shareUrl(`/ui/examples/${encodeURIComponent(id)}`, workspace);
}

export function memoryLink(id: string, workspace?: string): string {
  return shareUrl(`/ui/memories/${encodeURIComponent(id)}`, workspace);
}

/** A service, opened at one of its docs when `doc` is given. */
export function serviceLink(name: string, workspace?: string, doc?: string | null, section?: string | null): string {
  return shareUrl(`/ui/services/${encodeURIComponent(name)}`, workspace, doc ? { doc, ...(section ? { section } : {}) } : {});
}

/**
 * What to tell someone sharing a flow, example or memory their teammates may
 * not have: those are files, and reach the team only by being pushed.
 */
export function sharingNote(tier?: ItemTier, shipped?: ShipStatus): string | undefined {
  if (tier === 'local') return "It's only on this machine: move it to the team and push it so teammates can open it.";
  if (tier !== 'workspace' || shipped === 'shipped') return undefined;
  if (shipped === 'modified') return "Your latest changes aren't pushed, so teammates won't see them yet.";
  return "Teammates can open it once it's pushed.";
}

/**
 * Can a teammate have this example? A local one is on this machine only, and
 * a team one that was never pushed is too.
 */
export function isTeamVisible(ex: SavedExample): boolean {
  if (ex.tier === 'local') return false;
  if (ex.tier === 'workspace') return ex.shipped === 'shipped';
  return true;
}
