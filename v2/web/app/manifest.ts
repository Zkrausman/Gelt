import type { MetadataRoute } from 'next';

export default function manifest(): MetadataRoute.Manifest {
  return {
    name: 'Gelt — Evidence workspace',
    short_name: 'Gelt',
    description: 'Candidate evidence, readiness boundaries and synthetic test results.',
    start_url: '/',
    display: 'standalone',
    background_color: '#201F21',
    theme_color: '#201F21',
    icons: [
      { src: '/icon', sizes: 'any', type: 'image/svg+xml', purpose: 'any' },
      { src: '/gelt-delta-maskable.svg', sizes: 'any', type: 'image/svg+xml', purpose: 'maskable' },
    ],
  };
}
