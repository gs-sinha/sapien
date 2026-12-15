import { describe, expect, it } from 'vitest';
import { activeWorkspace, exampleLink, flowLink, isTeamVisible, memoryLink, operationLink, serviceLink, sharingNote, tryLink } from '../lib/shareLink';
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

  it('cover flows, examples, memories and services, with the open doc', () => {
    const base = 'http://sapien.localhost:7717/ui';
    expect(flowLink('f1', 'acme')).toBe(`${base}/flows/f1?workspace=acme`);
    expect(exampleLink('e1', 'acme')).toBe(`${base}/examples/e1?workspace=acme`);
    expect(memoryLink('m1', 'acme')).toBe(`${base}/memories/m1?workspace=acme`);
    expect(serviceLink('orders', 'acme', null, null)).toBe(`${base}/services/orders?workspace=acme`);
    expect(serviceLink('orders', 'acme', 'docs/a.md', 'Errors')).toBe(
      `${base}/services/orders?doc=docs%2Fa.md&section=Errors&workspace=acme`,
    );
  });

  it('warn when teammates cannot open the item yet', () => {
    expect(sharingNote('local')).toMatch(/only on this machine/);
    expect(sharingNote('workspace', 'untracked')).toMatch(/once it's pushed/);
    expect(sharingNote('workspace', 'unpushed')).toMatch(/once it's pushed/);
    expect(sharingNote('workspace', 'modified')).toMatch(/latest changes/);
    expect(sharingNote('workspace', 'shipped')).toBeUndefined();
    expect(sharingNote('service')).toBeUndefined();
    expect(sharingNote()).toBeUndefined();
  });
});
