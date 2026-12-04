import { goto } from '$app/navigation';
import { api } from '$lib/api';
import { realtime } from '$lib/api/events';
import { app } from '$lib/stores/app.svelte';

/** POST /auth/logout (always succeeds), forget the session, go to /login. */
export async function logout(): Promise<void> {
	try {
		await api.POST('/auth/logout');
	} catch {
		// Logging out locally is still right when the server is unreachable.
	}
	realtime.disconnect();
	app.reset();
	await goto('/login', { replaceState: true });
}
