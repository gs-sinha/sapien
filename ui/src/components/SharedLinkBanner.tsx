import { useSharedLink } from '../state/sharedLink';
import type { SharedLinkProblem } from '../state/sharedLink';

function explain({ workspace, reason, detail }: SharedLinkProblem): string {
  switch (reason) {
    case 'missing':
      return `This link is for the workspace “${workspace}”, which isn’t on this machine. Add it from the workspace picker, or ask whoever shared the link for its repository.`;
    case 'ambiguous':
      return `This link is for the workspace “${workspace}”, and this machine has more than one with that name. Choose the right one in the workspace picker.`;
    case 'unavailable':
      return `This link is for the workspace “${workspace}”, which can’t be opened: ${detail}`;
  }
}

// Shown when a shared link names a workspace this tab could not switch to.
// The page below is then read from the current workspace, where the same id
// may be missing or mean something else, so it is said for as long as it is
// true rather than in a toast.
export function SharedLinkBanner() {
  const problem = useSharedLink((s) => s.problem);
  const dismiss = useSharedLink((s) => s.dismiss);
  if (!problem) return null;
  return (
    <div
      role="status"
      className="flex items-center justify-between gap-3 bg-amber-100 px-3 py-2 text-xs text-amber-900 dark:bg-amber-950 dark:text-amber-100"
    >
      <span>{explain(problem)}</span>
      <button
        type="button"
        onClick={dismiss}
        className="shrink-0 rounded border border-current px-2 py-0.5 font-medium hover:bg-black/5 dark:hover:bg-white/10"
      >
        Dismiss
      </button>
    </div>
  );
}
