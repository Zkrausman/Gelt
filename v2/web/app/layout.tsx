import type { Metadata } from 'next';
import WorkspaceNavigation from '../components/WorkspaceNavigation';
import './globals.css';

export const metadata: Metadata = {
  title: { default: 'Gelt — Evidence workspace', template: '%s | Gelt' },
  description: 'Candidate evidence, readiness boundaries and synthetic test results. Trading disabled.',
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return <html lang="en"><body>
    <a className="gelt-skip" href="#gelt-content">Skip to content</a>
    <WorkspaceNavigation />
    <div id="gelt-content" tabIndex={-1}>{children}</div>
  </body></html>;
}
