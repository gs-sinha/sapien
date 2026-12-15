import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { WorkspaceInfo } from '../state/workspace';

// Modules are re-imported per case: the selection is read once at load,
// which is the moment a shared link is opened.
const list = vi.fn();
vi.mock('../api/client', () => ({ workspacesApi: { list: () => list() } }));

const KEY = 'sapien:workspace';
const home: WorkspaceInfo = { dir: '/me/home', name: 'home', primary: true };
const acme: WorkspaceInfo = { dir: '/me/acme', name: 'acme' };
const other: WorkspaceInfo = { dir: '/me/other', name: 'other' };

async function open(url: string, timeoutMs?: number) {
  window.history.replaceState(null, '', url);
  vi.resetModules();
  const shared = await import('../state/sharedLink');
  const ws = await import('../state/workspace');
  await shared.openSharedLink(timeoutMs);
  return { current: ws.currentWorkspace(), problem: shared.useSharedLink.getState().problem };
}
const here = () => window.location.pathname + window.location.search + window.location.hash;

beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  list.mockReset().mockResolvedValue([home, acme, other]);
});

describe('opening a shared link', () => {
  it('does nothing at all for a URL that names no workspace', async () => {
    localStorage.setItem(KEY, '/me/other');
    const { current } = await open('/ui/operations/a.b?q=1#x');
    expect(list).not.toHaveBeenCalled();
    expect(current).toBe('/me/other');
    expect(sessionStorage.getItem(KEY)).toBeNull();
    expect(here()).toBe('/ui/operations/a.b?q=1#x');
  });

  it('switches this tab, leaves the seed for new tabs, and drops only its own param', async () => {
    localStorage.setItem(KEY, '/me/other');
    const { current, problem } = await open('/ui/try/a.b?example=ex1&workspace=acme#x');
    expect(current).toBe('/me/acme');
    expect(sessionStorage.getItem(KEY)).toBe('/me/acme');
    expect(localStorage.getItem(KEY)).toBe('/me/other');
    expect(problem).toBeNull();
    expect(here()).toBe('/ui/try/a.b?example=ex1#x');
  });

  it('selects the primary as "", like the picker', async () => {
    sessionStorage.setItem(KEY, '/me/other');
    expect((await open('/ui/operations/a.b?workspace=home')).current).toBe('');
  });

  it('leaves a tab already in that workspace alone', async () => {
    const { current } = await open('/ui/operations/a.b?workspace=home');
    expect(current).toBe('');
    expect(sessionStorage.getItem(KEY)).toBeNull();
    expect(here()).toBe('/ui/operations/a.b');
  });

  it('reports a workspace this machine does not have, and stays put', async () => {
    sessionStorage.setItem(KEY, '/me/other');
    const { current, problem } = await open('/ui/operations/a.b?workspace=nope');
    expect(current).toBe('/me/other');
    expect(problem).toEqual({ workspace: 'nope', reason: 'missing' });
    expect(here()).toContain('workspace=nope');
  });

  it('does not guess between workspaces of one name, but prefers the open one', async () => {
    list.mockResolvedValue([home, acme, { ...acme, dir: '/me/acme2' }]);
    expect((await open('/ui/operations/a.b?workspace=acme')).problem?.reason).toBe('ambiguous');

    sessionStorage.setItem(KEY, '/me/acme2');
    const again = await open('/ui/operations/a.b?workspace=acme');
    expect(again).toEqual({ current: '/me/acme2', problem: null });
  });

  it('does not switch to a workspace that fails to load', async () => {
    list.mockResolvedValue([home, { ...acme, error: 'bad yaml' }]);
    const { current, problem } = await open('/ui/operations/a.b?workspace=acme');
    expect(current).toBe('');
    expect(problem).toEqual({ workspace: 'acme', reason: 'unavailable', detail: 'bad yaml' });
  });

  it('keeps the param when signed out, so the reload after `sapien ui` works', async () => {
    list.mockRejectedValue(new Error('401'));
    const { current, problem } = await open('/ui/operations/a.b?workspace=acme');
    expect({ current, problem }).toEqual({ current: '', problem: null });
    expect(here()).toBe('/ui/operations/a.b?workspace=acme');
  });

  it('gives up on a daemon that never answers', async () => {
    list.mockReturnValue(new Promise(() => {}));
    expect((await open('/ui/operations/a.b?workspace=acme', 10)).current).toBe('');
  });
});
