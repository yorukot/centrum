import { sveltekit } from '@sveltejs/kit/vite';
import tailwindcss from '@tailwindcss/vite';
import { defineConfig } from 'vite';

const backend = process.env.CENTRUM_BACKEND_URL ?? 'http://127.0.0.1:8080';
// Extra Host names the dev/preview server answers to (comma-separated), e.g. a tunnel:
// CENTRUM_ALLOWED_HOSTS=.trycloudflare.com (a leading dot allows every subdomain).
const allowedHosts = process.env.CENTRUM_ALLOWED_HOSTS?.split(',')
	.map((h) => h.trim())
	.filter(Boolean);

export default defineConfig({
	plugins: [tailwindcss(), sveltekit()],
	server: {
		port: 5173,
		strictPort: true,
		allowedHosts,
		proxy: {
			'/api': {
				target: backend,
				changeOrigin: true,
				// Keep Server-Sent Events streaming through the proxy: disable
				// buffering/compression and never time the socket out.
				timeout: 0,
				proxyTimeout: 0,
				configure(proxy) {
					proxy.on('proxyReq', (proxyReq, req) => {
						if (req.headers.accept?.includes('text/event-stream')) {
							proxyReq.setHeader('Cache-Control', 'no-cache');
							proxyReq.setHeader('Accept-Encoding', 'identity');
						}
					});
					proxy.on('proxyRes', (proxyRes) => {
						if (proxyRes.headers['content-type']?.includes('text/event-stream')) {
							proxyRes.headers['cache-control'] = 'no-cache, no-transform';
							proxyRes.headers['x-accel-buffering'] = 'no';
						}
					});
				}
			}
		}
	},
	preview: {
		port: 4173,
		allowedHosts,
		proxy: {
			'/api': { target: backend, changeOrigin: true }
		}
	}
});
