<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { CircleAlert, Users } from '@lucide/svelte';
	import { ApiError, api, unwrap, type Schema } from '$lib/api';
	import { workspaceOf } from '$lib/api/workspace';
	import Badge from '$lib/components/ui/Badge.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';
	import { app } from '$lib/stores/app.svelte';
	import { TEAM_ROLE_LABEL } from '$lib/types/domain';
	import AuthHeader from '../../AuthHeader.svelte';

	const code = $derived(page.params.code ?? '');

	let invite = $state<Schema<'InvitePreview'> | null>(null);
	let me = $state<Schema<'Me'> | null>(null);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let accepting = $state(false);
	let acceptError = $state<string | null>(null);

	const alreadyMember = $derived(!!me && !!invite && workspaceOf(me)?.id === invite.team.id);

	$effect(() => {
		const current = code;
		loading = true;
		loadError = null;
		void Promise.all([
			unwrap(api.GET('/invites/{code}', { params: { path: { code: current } } })),
			// Anonymous visitors get 401 here; that is expected (no redirect on /invite).
			unwrap(api.GET('/me')).catch(() => null)
		])
			.then(([preview, principal]) => {
				invite = preview;
				me = principal?.kind === 'human' ? principal : null;
			})
			.catch((e) => {
				loadError =
					e instanceof ApiError && e.status === 404
						? 'This invite does not exist or was revoked.'
						: e instanceof Error
							? e.message
							: 'Could not load the invite';
			})
			.finally(() => (loading = false));
	});

	async function accept() {
		accepting = true;
		acceptError = null;
		try {
			await unwrap(api.POST('/invites/{code}/accept', { params: { path: { code } } }));
			app.reset();
			await goto('/', { replaceState: true });
		} catch (e) {
			acceptError = e instanceof Error ? e.message : 'Could not accept the invite';
		} finally {
			accepting = false;
		}
	}

	async function open() {
		app.reset();
		await goto('/');
	}
</script>

<svelte:head><title>Join workspace · Centrum</title></svelte:head>

<AuthHeader title="You're invited" subtitle="Accept to join this Centrum workspace." />

<div class="flex flex-col gap-4">
	{#if loading}
		<div class="flex items-center gap-3 rounded-lg border border-border bg-bg-subtle px-3.5 py-3">
			<Skeleton class="size-9 rounded-md" />
			<div class="flex flex-col gap-1.5">
				<Skeleton class="h-3.5 w-32" />
				<Skeleton class="h-3 w-20" />
			</div>
		</div>
	{:else if loadError || !invite}
		<div
			class="flex items-start gap-3 rounded-lg border border-border bg-bg-subtle px-3.5 py-3 text-sm"
		>
			<CircleAlert class="mt-0.5 size-4 shrink-0 text-danger" />
			<div class="flex flex-col gap-0.5">
				<span class="font-medium text-fg">Invite unavailable</span>
				<span class="text-muted">{loadError}</span>
			</div>
		</div>
		<Button href="/login" class="w-full">Go to Centrum</Button>
	{:else}
		<div class="flex items-center gap-3 rounded-lg border border-border bg-bg-subtle px-3.5 py-3">
			<span
				class="grid size-9 shrink-0 place-items-center rounded-md border border-border bg-surface text-muted"
			>
				<Users class="size-4" />
			</span>
			<div class="flex min-w-0 flex-1 flex-col">
				<span class="truncate text-sm font-medium text-fg">{invite.team.name}</span>
				<span class="text-xs text-muted">
					Join as {TEAM_ROLE_LABEL[invite.role].toLowerCase()} ·
					{#if invite.status === 'valid'}
						expires <RelativeTime date={invite.expires_at} />
					{:else if invite.status === 'expired'}
						expired
					{:else}
						already used
					{/if}
				</span>
			</div>
			{#if invite.status !== 'valid'}
				<Badge tone="danger">{invite.status === 'expired' ? 'Expired' : 'Used'}</Badge>
			{/if}
		</div>

		{#if alreadyMember}
			<p class="text-center text-sm text-muted">You are already a member of this workspace.</p>
			<Button variant="primary" class="w-full" onclick={open}>Open {invite.team.name}</Button>
		{:else if invite.status !== 'valid'}
			<p class="text-center text-sm text-muted">Ask an owner or admin for a new invite link.</p>
		{:else if me}
			<Button variant="primary" class="w-full" icon={Users} loading={accepting} onclick={accept}>
				Join {invite.team.name}
			</Button>
			{#if acceptError}<p role="alert" class="text-center text-xs text-danger">
					{acceptError}
				</p>{/if}
			<p class="text-center text-xs text-faint">Signed in as {me.user?.email}</p>
		{:else}
			<Button variant="primary" class="w-full" href="/register?invite={encodeURIComponent(code)}">
				Create an account to join
			</Button>
			<p class="text-center text-sm text-muted">
				Already have an account?
				<a
					href="/login?redirect={encodeURIComponent(`/invite/${code}`)}"
					class="font-medium text-fg hover:text-accent-text"
				>
					Log in
				</a>
			</p>
		{/if}
	{/if}
</div>
