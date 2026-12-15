import React from 'react';
import ReactDOM from 'react-dom/client';
import { App } from './App';
import { openSharedLink } from './state/sharedLink';
import './index.css';

// A shared link picks the workspace before the first request is made; any
// other URL resolves immediately (state/sharedLink.ts).
void openSharedLink().finally(() => {
  ReactDOM.createRoot(document.getElementById('root')!).render(
    <React.StrictMode>
      <App />
    </React.StrictMode>,
  );
});
