import type { Metadata } from 'next';
import ReportDirectoryView from '../../components/ReportDirectoryView';

export const metadata: Metadata = { title: 'Saved Reports' };

export default function ReportDirectoryPage() {
  return <ReportDirectoryView />;
}
