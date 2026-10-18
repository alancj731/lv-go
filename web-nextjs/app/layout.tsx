import type { Metadata } from 'next';
import './globals.css';

export const metadata: Metadata = {
  title: 'Callperator',
  description: 'Plan, place, and review AI-assisted outbound calls.',
};

export default function RootLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return (
    <html lang="en">
      <body>{children}</body>
    </html>
  );
}
