import { redirect } from '@sveltejs/kit';
import { app } from '$lib/stores/app.svelte';
import type { PageLoad } from './$types';

/** `/` is home: the current competition's challenge list, else the competition list. */
export const load: PageLoad = async ({ parent }) => {
	await parent();
	redirect(307, app.home);
};
