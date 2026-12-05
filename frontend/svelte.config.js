import adapter from '@sveltejs/adapter-static';
import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';

/** @type {import('@sveltejs/kit').Config} */
const config = {
	preprocess: vitePreprocess(),
	compilerOptions: {
		// Svelte 5 runes everywhere; legacy `export let` / `$:` are compile errors.
		runes: true
	},
	kit: {
		// A static SPA: the Go server embeds build/ and answers every other path
		// with index.html (docs/src/content/docs/deployment/overview.md, "One image").
		// precompress writes .br and .gz copies, which the server sends as they are.
		adapter: adapter({ pages: 'build', assets: 'build', fallback: 'index.html', precompress: true })
	}
};

export default config;
