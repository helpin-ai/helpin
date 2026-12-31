import type { Metadata, Viewport } from 'next';
import Script from 'next/script';
import { SITE_URL } from '@/lib/metadata';
import { CustomerIoAnalytics } from './CustomerIoAnalytics';
import './globals.css';

export const metadata: Metadata = {
  applicationName: 'Helpin',
  metadataBase: new URL(SITE_URL),
  icons: {
    icon: [
      { url: '/favicon.ico?v=20260804-4', sizes: 'any' },
      { url: '/favicon.svg?v=20260804-4', type: 'image/svg+xml', media: '(prefers-color-scheme: light)' },
      { url: '/favicon-dark.svg?v=20260804-4', type: 'image/svg+xml', media: '(prefers-color-scheme: dark)' },
      { url: '/favicon-32x32.png?v=20260804-4', type: 'image/png', sizes: '32x32', media: '(prefers-color-scheme: light)' },
      { url: '/favicon-32x32-dark.png?v=20260804-4', type: 'image/png', sizes: '32x32', media: '(prefers-color-scheme: dark)' },
      { url: '/favicon-16x16.png?v=20260804-4', type: 'image/png', sizes: '16x16', media: '(prefers-color-scheme: light)' },
      { url: '/favicon-16x16-dark.png?v=20260804-4', type: 'image/png', sizes: '16x16', media: '(prefers-color-scheme: dark)' },
    ],
    apple: '/apple-touch-icon.png?v=20260804',
  },
  manifest: '/site.webmanifest?v=20260804',
};

export const viewport: Viewport = {
  themeColor: '#1E1C1A',
};

export default function RootLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  return (
    <html lang="en">
      <body>
        <main>{children}</main>

        {/* Usermaven */}
        <Script
          id="um-tracker"
          strategy="afterInteractive"
          data-tracking-host="https://events.usermaven.com"
          data-key="UMpgKYZLxR"
          data-autocapture="true"
          data-form-tracking="all"
          src="https://t.usermaven.com/lib.js"
        />
        <Script id="um-init" strategy="afterInteractive">{`
          window.usermaven = window.usermaven || function(){ (window.usermavenQ = window.usermavenQ || []).push(arguments); };
        `}</Script>

        <CustomerIoAnalytics />
      </body>
    </html>
  );
}
