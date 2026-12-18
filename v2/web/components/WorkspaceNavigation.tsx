'use client';

import React from 'react';
import Image from 'next/image';
import Link from 'next/link';
import { usePathname } from 'next/navigation';

export function NavigationHeader({ pathname }: { pathname: string | null }) {
  const current = (href: string): 'page' | undefined => pathname === href ? 'page' : undefined;
  // Keep the owner session and the long-running observer free of speculative route loads.
  const prefetch = pathname === '/observer' || pathname === '/connect' ? false : undefined;
  return <header className="gelt-header"><Link prefetch={prefetch} className="gelt-brand" href="/" aria-label="Gelt home" aria-current={current('/')}><Image className="gelt-brand-logo" src="/icon.jpg" alt="Gelt" width={46} height={46} unoptimized /></Link>
    <nav aria-label="Gelt navigation">
      <Link prefetch={prefetch} href="/observer" aria-current={current('/observer')}>24h observer</Link>
      <Link prefetch={prefetch} href="/research" aria-current={current('/research')}>Evidence</Link>
      <Link prefetch={prefetch} href="/orders" aria-current={current('/orders')}>Readiness</Link>
      <Link prefetch={prefetch} href="/simulation" aria-current={current('/simulation')}>Synthetic test results</Link>
      <Link prefetch={prefetch} href="/options-desk" aria-current={current('/options-desk')}>Options desk</Link>
      <Link prefetch={prefetch} href="/paper-journal" aria-current={current('/paper-journal')}>Paper journal</Link>
      <Link prefetch={prefetch} href="/backtest-risk" aria-current={current('/backtest-risk')}>Backtest &amp; Portfolio Risk</Link>
      <Link prefetch={prefetch} href="/payoff-stress" aria-current={current('/payoff-stress')}>Payoff &amp; Stress Grid</Link>
      <Link prefetch={prefetch} href="/history" aria-current={current('/history')}>History</Link>
      <Link prefetch={prefetch} href="/connect" aria-current={current('/connect')}>Owner session</Link>
    </nav>
    <span className="gelt-disabled">Trading disabled</span>
  </header>;
}

export default function WorkspaceNavigation() {
  return <NavigationHeader pathname={usePathname()} />;
}
