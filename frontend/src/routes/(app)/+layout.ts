import { error, redirect } from '@sveltejs/kit';
import { ApiError } from '$lib/api';
import { app } from '$lib/stores/app.svelte';
import type { LayoutLoad } from './$types';

/**
 * Loads the session for the authenticated shell: GET /me (user + workspace), GET /info, the
 * workspace's competitions, the current competition's categories and challenges
 * (see `$lib/stores/app.svelte.ts`). Runs once; pages read `app` directly.
 *
 * - 401 → /login?redirect=… (the API client middleware does the same for later requests).
 * - Not a member of the workspace (e.g. removed) → /join ("ask an owner for an invite link").
 */
export const load: LayoutLoad = async ({ fetch }) => {
	if (!app.loaded) {
		try {
			await app.load(fetch);
		} catch (e) {
			if (e instanceof ApiError && e.status === 401) {
				const here = location.pathname + location.search;
				redirect(307, `/login?redirect=${encodeURIComponent(here)}`);
			}
			const status = e instanceof ApiError && e.status >= 400 ? e.status : 503;
			error(status, e instanceof Error ? e.message : 'Could not load your session');
		}
	}
	if (!app.workspace) redirect(307, '/join');
	return {};
};
