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
      { src: '/icon-square.png', sizes: '2048x2048', type: 'image/png', purpose: 'any' },
    ],
  };
}
