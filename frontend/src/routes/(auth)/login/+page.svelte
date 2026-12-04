<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { ApiError, api, unwrap } from '$lib/api';
	import { setupRequired } from '$lib/api/workspace';
	import Button from '$lib/components/ui/Button.svelte';
	import Field from '$lib/components/ui/Field.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import { app } from '$lib/stores/app.svelte';
	import AuthHeader from '../AuthHeader.svelte';

	let email = $state('');
	let password = $state('');
	let busy = $state(false);
	let error = $state<string | null>(null);
	let fieldErrors = $state<Record<string, string>>({});

	// A fresh install has no accounts to log in to: send the visitor to create the first one.
	$effect(() => {
		void unwrap(api.GET('/info'))
			.then((info) => {
				if (setupRequired(info)) void goto('/register', { replaceState: true });
			})
			.catch(() => {});
	});

	/** Only same-origin paths; never bounce back to an auth page. */
	const redirectTo = $derived.by(() => {
		const target = page.url.searchParams.get('redirect') ?? '';
		return target.startsWith('/') && !target.startsWith('//') && !target.startsWith('/login')
			? target
			: '/';
	});

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		busy = true;
		error = null;
		fieldErrors = {};
		try {
			await unwrap(api.POST('/auth/login', { body: { email: email.trim(), password } }));
			app.reset();
			await goto(redirectTo, { replaceState: true });
		} catch (e) {
			if (e instanceof ApiError && e.is('validation')) fieldErrors = e.fieldErrors;
			else if (e instanceof ApiError && e.is('invalid-credentials'))
				error = 'That email and password combination is not right.';
			else error = e instanceof Error ? e.message : 'Could not log in';
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>Log in · Centrum</title></svelte:head>

<AuthHeader title="Log in to Centrum" subtitle="Your shared CTF workspace." />

<form class="flex flex-col gap-4" onsubmit={submit} novalidate>
	<Field label="Email" for="email" error={fieldErrors.email}>
		<Input
			id="email"
			type="email"
			autocomplete="email"
			placeholder="you@example.com"
			bind:value={email}
			invalid={!!fieldErrors.email || !!error}
			required
		/>
	</Field>
	<Field label="Password" for="password" error={fieldErrors.password}>
		<Input
			id="password"
			type="password"
			autocomplete="current-password"
			bind:value={password}
			invalid={!!fieldErrors.password || !!error}
			required
		/>
	</Field>
	{#if error}
		<p role="alert" class="-mt-1 text-xs text-danger">{error}</p>
	{/if}
	<Button
		type="submit"
		variant="primary"
		class="mt-1 w-full"
		loading={busy}
		disabled={!email.trim() || !password}
	>
		Continue
	</Button>
</form>

<p class="mt-6 text-center text-sm text-muted">
	No account yet?
	<a
		href={redirectTo.startsWith('/invite/')
			? `/register?invite=${encodeURIComponent(redirectTo.slice(8))}`
			: '/register'}
		class="font-medium text-fg hover:text-accent-text"
	>
		Create one
	</a>
</p>
