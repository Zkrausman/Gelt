import type { Metadata } from 'next';
import PayoffStressView from '../../components/PayoffStressView';

export const metadata: Metadata = { title: 'Payoff & Stress-Test Grid' };

export default function PayoffStressPage() {
  return <PayoffStressView />;
}
