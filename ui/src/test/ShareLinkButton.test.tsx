import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { SharedLinkBanner } from '../components/SharedLinkBanner';
import { ShareLinkButton } from '../components/ShareLinkButton';
import { operationLink } from '../lib/shareLink';
import { useSharedLink } from '../state/sharedLink';
import { useToasts } from '../state/toast';
import { useWorkspace } from '../state/workspace';

const writeText = vi.fn();
const URL_ = 'http://sapien.localhost:7717/ui/operations/a.b?workspace=acme';

beforeEach(() => {
  writeText.mockReset().mockResolvedValue(undefined);
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
  useToasts.setState({ toasts: [] });
  useWorkspace.setState({ current: '', list: [{ dir: '/me/secret-path', name: 'acme', primary: true }] });
});

describe('ShareLinkButton', () => {
  it('copies a link naming the workspace, never its path, and says so', async () => {
    render(<ShareLinkButton link={(ws) => operationLink('a.b', ws)} note="More." />);
    fireEvent.click(screen.getByRole('button', { name: 'Copy link' }));
    await waitFor(() => expect(useToasts.getState().toasts[0]?.message).toBe('Link copied. More.'));
    expect(writeText).toHaveBeenCalledWith(URL_);
  });

  it('shows the link when the clipboard is refused or missing', async () => {
    Object.defineProperty(navigator, 'clipboard', { value: undefined, configurable: true });
    render(<ShareLinkButton link={(ws) => operationLink('a.b', ws)} />);
    fireEvent.click(screen.getByRole('button', { name: 'Copy link' }));
    await waitFor(() => expect(useToasts.getState().toasts[0]?.message).toContain(URL_));
  });
});

describe('SharedLinkBanner', () => {
  it('is absent until a link fails, then names the workspace and can be dismissed', async () => {
    render(<SharedLinkBanner />);
    expect(screen.queryByRole('status')).toBeNull();
    useSharedLink.setState({ problem: { workspace: 'acme', reason: 'missing' } });
    expect(await screen.findByRole('status')).toHaveTextContent('acme');
    fireEvent.click(screen.getByRole('button', { name: 'Dismiss' }));
    await waitFor(() => expect(screen.queryByRole('status')).toBeNull());
  });
});
