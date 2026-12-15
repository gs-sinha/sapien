import { describe, expect, it } from 'vitest';
import { activeWorkspace, isTeamVisible, operationLink, tryLink } from '../lib/shareLink';
import type { SavedExample } from '../api/types';

const ex = (over: Partial<SavedExample>) => ({ id: 'ex1', ...over }) as SavedExample;

describe('share links', () => {
  it('use the default origin, whatever this tab is on, and name the workspace', () => {
    expect(operationLink('orders.createOrder', 'acme')).toBe(
      'http://sapien.localhost:7717/ui/operations/orders.createOrder?workspace=acme',
    );
  });

  it('escape ids and names', () => {
    const url = new URL(operationLink('orders.GET /v1/orders/{id}?x', 'acme & co'));
    expect(decodeURIComponent(url.pathname)).toBe('/ui/operations/orders.GET /v1/orders/{id}?x');
    expect(url.pathname.split('/')).toHaveLength(4);
    expect([...url.searchParams]).toEqual([['workspace', 'acme & co']]);
  });

  it('leave out what is not known', () => {
    expect(operationLink('a.b')).toBe('http://sapien.localhost:7717/ui/operations/a.b');
    expect(tryLink('a.b', 'acme')).toBe('http://sapien.localhost:7717/ui/try/a.b?workspace=acme');
    expect(tryLink('a.b', 'acme', 'ex1')).toBe('http://sapien.localhost:7717/ui/try/a.b?example=ex1&workspace=acme');
  });

  it('count an example as the team’s only once a teammate can have it', () => {
    expect(isTeamVisible(ex({ tier: 'local' }))).toBe(false);
    expect(isTeamVisible(ex({ tier: 'workspace', shipped: 'untracked' }))).toBe(false);
    expect(isTeamVisible(ex({ tier: 'workspace', shipped: 'unpushed' }))).toBe(false);
    expect(isTeamVisible(ex({ tier: 'workspace' }))).toBe(false);
    expect(isTeamVisible(ex({ tier: 'workspace', shipped: 'shipped' }))).toBe(true);
    expect(isTeamVisible(ex({ tier: 'service' }))).toBe(true);
    expect(isTeamVisible(ex({}))).toBe(true);
  });

  it('read "" as the daemon’s primary', () => {
    const list = [{ dir: '/a', name: 'a' }, { dir: '/b', name: 'b', primary: true }];
    expect(activeWorkspace(list, '')?.name).toBe('b');
    expect(activeWorkspace(list, '/a')?.name).toBe('a');
    expect(activeWorkspace([], '')).toBeUndefined();
  });
});
