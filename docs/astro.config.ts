import tailwindcss from '@tailwindcss/vite';
import { defineConfig } from 'astro/config';

// The internal docs site: static pages, built and read locally (see AGENTS.md).
export default defineConfig({
	// The dev server and the preview listen on this machine only.
	server: { host: '127.0.0.1', port: 4321 },
	markdown: {
		// Code takes its colors from the design tokens, as --astro-code-* variables
		// (see src/styles/docs.css), so it follows the light and dark themes.
		shikiConfig: { theme: 'css-variables' },
		// Mermaid blocks stay plain text for src/lib/mermaid.ts to draw.
		syntaxHighlight: { type: 'shiki', excludeLangs: ['mermaid'] }
	},
	// The toolbar's apps fetch from astro.build; the site needs none of them.
	devToolbar: { enabled: false },
	vite: {
		plugins: [tailwindcss()],
		server: {
			fs: {
				// The site reads two files from outside docs/ in the browser: the API
				// page's openapi.yaml, and the wordmark's font from the web app.
				allow: ['.', '../openapi.yaml', '../frontend/static/fonts/']
			}
		}
	}
});
