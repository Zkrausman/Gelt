import type { Metadata } from 'next';
import BacktestRiskView from '../../components/BacktestRiskView';

export const metadata: Metadata = { title: 'Backtest & Portfolio Greeks / Risk' };

export default function BacktestRiskPage() {
  return <BacktestRiskView />;
}
