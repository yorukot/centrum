<script lang="ts">
	import { Check, Link } from '@lucide/svelte';
	import { ApiError, api, unwrap, type Schema } from '$lib/api';
	import Button from '$lib/components/ui/Button.svelte';
	import CopyButton from '$lib/components/ui/CopyButton.svelte';
	import Dialog from '$lib/components/ui/Dialog.svelte';
	import Field from '$lib/components/ui/Field.svelte';
	import SegmentedControl from '$lib/components/ui/SegmentedControl.svelte';
	import Select from '$lib/components/ui/Select.svelte';
	import { formatAbsolute } from '$lib/utils';
	import { ROLE_DESCRIPTION } from './roles';

	interface Props {
		open?: boolean;
		teamId: string;
		workspaceName: string;
		onCreated?: (invite: Schema<'Invite'>) => void;
	}

	let { open = $bindable(false), teamId, workspaceName, onCreated }: Props = $props();

	let role = $state<Schema<'InviteRole'>>('member');
	let hours = $state('168');
	let busy = $state(false);
	let error = $state<string | null>(null);
	let invite = $state<Schema<'Invite'> | null>(null);

	const expiries = [
		{ value: '24', label: '1 day' },
		{ value: '72', label: '3 days' },
		{ value: '168', label: '7 days' },
		{ value: '720', label: '30 days' }
	];

	// A fresh form every time the dialog opens.
	$effect(() => {
		if (open) {
			role = 'member';
			hours = '168';
			error = null;
			invite = null;
		}
	});

	async function create(event: SubmitEvent) {
		event.preventDefault();
		busy = true;
		error = null;
		try {
			invite = await unwrap(
				api.POST('/teams/{teamId}/invites', {
					params: { path: { teamId } },
					body: { role, expires_in_hours: Number(hours) }
				})
			);
			onCreated?.(invite);
		} catch (e) {
			error = e instanceof ApiError ? e.message : 'Could not create the invite';
		} finally {
			busy = false;
		}
	}
</script>

<Dialog
	bind:open
	title={invite ? 'Invite link ready' : `Invite to ${workspaceName}`}
	description={invite
		? 'Send this link to the person you want to invite. It works once.'
		: 'Create a single-use link. Whoever opens it can create an account or log in and join.'}
	size="sm"
>
	{#if invite}
		<div class="flex flex-col gap-3">
			<div
				class="flex h-9 items-center gap-2 rounded-md border border-control-border bg-input pr-1 pl-2.5"
			>
				<Link class="size-3.5 shrink-0 text-faint" />
				<input
					readonly
					value={invite.url}
					aria-label="Invite link"
					class="min-w-0 flex-1 bg-transparent font-mono text-xs text-fg outline-none"
					onfocus={(e) => e.currentTarget.select()}
					data-autofocus
				/>
				<CopyButton
					value={invite.url}
					label="Copy link"
					toastMessage="Invite link copied"
					size="sm"
				/>
			</div>
			<p class="text-xs text-muted">
				Joins as <span class="font-medium text-fg">{invite.role}</span> · expires {formatAbsolute(
					invite.expires_at
				)}
			</p>
		</div>
	{:else}
		<form id="create-invite" class="flex flex-col gap-4" onsubmit={create}>
			<Field label="Role" hint={ROLE_DESCRIPTION[role]}>
				<SegmentedControl
					aria-label="Role"
					options={[
						{ value: 'member', label: 'Member' },
						{ value: 'admin', label: 'Admin' }
					]}
					value={role}
					onValueChange={(v) => (role = v as Schema<'InviteRole'>)}
					size="md"
					class="self-start"
				/>
			</Field>
			<Field label="Expires after" for="invite-expiry">
				<Select id="invite-expiry" options={expiries} bind:value={hours} class="w-40" />
			</Field>
			{#if error}<p role="alert" class="text-xs text-danger">{error}</p>{/if}
		</form>
	{/if}
	{#snippet footer()}
		{#if invite}
			<Button variant="primary" icon={Check} onclick={() => (open = false)}>Done</Button>
		{:else}
			<Button variant="ghost" onclick={() => (open = false)}>Cancel</Button>
			<Button type="submit" form="create-invite" variant="primary" icon={Link} loading={busy}>
				Create link
			</Button>
		{/if}
	{/snippet}
</Dialog>
