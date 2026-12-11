'use client';

import React from 'react';
import Image from 'next/image';
import Link from 'next/link';
import { usePathname } from 'next/navigation';

export function NavigationHeader({ pathname }: { pathname: string | null }) {
  const current = (href: string): 'page' | undefined => pathname === href ? 'page' : undefined;
  return <header className="gelt-header"><Link className="gelt-brand" href="/" aria-label="Gelt home" aria-current={current('/')}><Image className="gelt-brand-logo" src="/icon.png" alt="Gelt" width={2048} height={1152} unoptimized /></Link>
    <nav aria-label="Gelt navigation"><Link href="/research" aria-current={current('/research')}>Evidence</Link><Link href="/orders" aria-current={current('/orders')}>Readiness</Link><Link href="/simulation" aria-current={current('/simulation')}>Synthetic test results</Link><Link href="/options-desk" aria-current={current('/options-desk')}>Options desk</Link><Link href="/paper-journal" aria-current={current('/paper-journal')}>Paper journal</Link><Link href="/backtest-risk" aria-current={current('/backtest-risk')}>Backtest &amp; Portfolio Risk</Link><Link href="/payoff-stress" aria-current={current('/payoff-stress')}>Payoff &amp; Stress Grid</Link><Link href="/history" aria-current={current('/history')}>History</Link><Link href="/connect" aria-current={current('/connect')}>Owner session</Link></nav>
    <span className="gelt-disabled">Trading disabled</span>
  </header>;
}

export default function WorkspaceNavigation() {
  return <NavigationHeader pathname={usePathname()} />;
}
