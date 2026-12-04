<script lang="ts">
	import { goto } from '$app/navigation';
	import { ArrowRight, LogOut } from '@lucide/svelte';
	import { api, unwrap, type Schema } from '$lib/api';
	import { workspaceOf } from '$lib/api/workspace';
	import Button from '$lib/components/ui/Button.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import { logout } from '$lib/features/teams/session';
	import AuthHeader from '../AuthHeader.svelte';

	/**
	 * Signed in, but not a member of the workspace (e.g. removed by an admin). Joining takes
	 * an invite link; there is nothing to create here.
	 */
	let me = $state<Schema<'Me'> | null>(null);
	let invite = $state('');

	// Signed out → /login (the API client redirects on 401); already a member → the app.
	$effect(() => {
		void unwrap(api.GET('/me'))
			.then((principal) => {
				me = principal;
				if (workspaceOf(principal)) void goto('/', { replaceState: true });
			})
			.catch(() => {});
	});

	function openInvite(event: SubmitEvent) {
		event.preventDefault();
		// Accept a full invite link or a bare code.
		const value = invite.trim();
		const code = value.match(/\/invite\/([^/?#\s]+)/)?.[1] ?? value;
		if (code) void goto(`/invite/${encodeURIComponent(code)}`);
	}
</script>

<svelte:head><title>No access · Centrum</title></svelte:head>

<AuthHeader title="You're not in this workspace yet" subtitle="Ask an owner for an invite link." />

<form class="flex gap-2" onsubmit={openInvite}>
	<Input
		bind:value={invite}
		placeholder="Paste the invite link"
		aria-label="Invite link or code"
		class="flex-1"
	/>
	<Button type="submit" icon={ArrowRight} disabled={!invite.trim()} aria-label="Open invite" />
</form>

<div class="mt-8 flex flex-col items-center gap-1">
	{#if me?.user}
		<p class="text-xs text-faint">Signed in as {me.user.email}</p>
	{/if}
	<Button variant="ghost" size="sm" icon={LogOut} onclick={() => void logout()}>Log out</Button>
</div>
