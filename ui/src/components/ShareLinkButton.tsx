import { activeWorkspace } from '../lib/shareLink';
import { pushToast } from '../state/toast';
import { useWorkspace } from '../state/workspace';

// "Copy link" for a page. `link` gets the active workspace's name and
// returns the URL (lib/shareLink.ts). `note` is appended to the
// confirmation, for anything on the page the link leaves out.
export function ShareLinkButton({ link, note, small = false }: { link: (workspace?: string) => string; note?: string; small?: boolean }) {
  const { list, current } = useWorkspace();

  const copy = async () => {
    const url = link(activeWorkspace(list, current)?.name);
    try {
      await navigator.clipboard.writeText(url);
      pushToast('success', note ? `Link copied. ${note}` : 'Link copied');
    } catch {
      // No clipboard access: show the link so it can still be copied by hand.
      pushToast('error', `Couldn’t copy the link: ${url}`);
    }
  };

  return (
    <button
      type="button"
      onClick={() => void copy()}
      title="Copy a link that opens this page in a teammate's Sapien"
      className={`shrink-0 rounded border border-slate-300 hover:bg-slate-100 dark:border-slate-700 dark:hover:bg-slate-800 ${
        small ? 'px-2 py-1 text-xs' : 'px-3 py-2 text-sm'
      }`}
    >
      Copy link
    </button>
  );
}
