<script lang="ts">
	import { goto } from '$app/navigation';
	import { LogOut } from '@lucide/svelte';
	import { ApiError, api, notifyError, unwrap } from '$lib/api';
	import SettingsPage from '$lib/components/shell/SettingsPage.svelte';
	import SettingsRow from '$lib/components/shell/SettingsRow.svelte';
	import SettingsSection from '$lib/components/shell/SettingsSection.svelte';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';
	import { toast } from '$lib/components/ui/toast';
	import { ROLE_DESCRIPTION } from '$lib/features/teams/roles';
	import { logout } from '$lib/features/teams/session';
	import { app } from '$lib/stores/app.svelte';
	import { TEAM_ROLE_LABEL } from '$lib/types/domain';
	import { formatDate, userAvatarUrl } from '$lib/utils';
	import { Resource } from '$lib/utils/resource.svelte';

	// The workspace is stored as a team; the API still addresses it by `teamId`.
	const teamId = $derived(app.teamId ?? '');
	const team = new Resource(() =>
		unwrap(api.GET('/teams/{teamId}', { params: { path: { teamId } } }))
	);

	$effect(() => {
		if (teamId) void team.reload();
	});

	let nameError = $state<string | null>(null);
	let saving = $state(false);
	let leaveOpen = $state(false);

	// Editable copy of the stored name; re-seeded when it changes (load, save).
	const storedName = $derived(team.data?.name ?? app.workspace?.name ?? '');
	let name = $derived(storedName);

	const dirty = $derived(!!name.trim() && name.trim() !== (team.data?.name ?? app.workspace?.name));

	async function saveName() {
		if (!dirty || saving) return;
		saving = true;
		nameError = null;
		try {
			const updated = await unwrap(
				api.PATCH('/teams/{teamId}', { params: { path: { teamId } }, body: { name: name.trim() } })
			);
			team.set(updated);
			await app.refreshMe();
			toast.success('Workspace renamed');
		} catch (e) {
			nameError = e instanceof ApiError ? (e.fieldErrors.name ?? e.message) : 'Could not rename';
		} finally {
			saving = false;
		}
	}

	async function leave() {
		const userId = app.user?.id;
		if (!userId) return;
		try {
			await unwrap(
				api.DELETE('/teams/{teamId}/members/{userId}', { params: { path: { teamId, userId } } })
			);
		} catch (e) {
			if (e instanceof ApiError && e.is('last-owner'))
				toast.error('The last owner cannot leave', {
					description: 'Make another member owner on the Members page first.'
				});
			else notifyError(e, 'Could not leave the workspace');
			throw e;
		}
		toast.success(`You left ${app.workspace?.name ?? 'the workspace'}`);
		app.reset();
		await goto('/', { replaceState: true });
	}
</script>

<SettingsPage title="General" description="Workspace settings and your profile.">
	<SettingsSection title="Workspace">
		<SettingsRow
			label="Workspace name"
			for="workspace-name"
			description={app.isAdmin
				? 'Shown in the sidebar and to everyone you invite.'
				: 'Only owners and admins can rename the workspace.'}
		>
			<div class="flex flex-col items-end gap-1">
				<div class="flex items-center gap-2">
					<Input
						id="workspace-name"
						bind:value={name}
						size="sm"
						class="w-56"
						maxlength={100}
						disabled={!app.isAdmin}
						invalid={!!nameError}
						onkeydown={(e: KeyboardEvent) => {
							if (e.key === 'Enter') void saveName();
						}}
					/>
					{#if app.isAdmin}
						<Button size="sm" loading={saving} disabled={!dirty} onclick={saveName}>Save</Button>
					{/if}
				</div>
				{#if nameError}<p class="text-xs text-danger" role="alert">{nameError}</p>{/if}
			</div>
		</SettingsRow>
		<SettingsRow label="Members" description="People with access to this workspace.">
			{#if team.data}
				<span class="tabular text-sm text-muted">{team.data.member_count}</span>
				<Button size="sm" variant="ghost" href="/members">Manage</Button>
			{:else}
				<Skeleton class="h-4 w-16" />
			{/if}
		</SettingsRow>
		<SettingsRow label="Created">
			{#if team.data}
				<span class="text-sm text-muted">{formatDate(team.data.created_at)}</span>
			{:else}
				<Skeleton class="h-4 w-20" />
			{/if}
		</SettingsRow>
	</SettingsSection>

	<SettingsSection title="Your profile" description="How other members and agents see you.">
		<SettingsRow label="Name">
			<span class="flex items-center gap-2 text-sm text-fg">
				<Avatar
					name={app.user?.display_name ?? ''}
					src={userAvatarUrl(app.user)}
					colorKey={app.user?.id}
					size="sm"
				/>
				{app.user?.display_name}
			</span>
		</SettingsRow>
		<SettingsRow label="Email">
			<span class="text-sm text-muted">{app.user?.email}</span>
		</SettingsRow>
		<SettingsRow
			label="Role"
			description={app.workspace?.role ? ROLE_DESCRIPTION[app.workspace.role] : undefined}
		>
			<span class="text-sm text-fg">
				{app.workspace?.role ? TEAM_ROLE_LABEL[app.workspace.role] : '—'}
			</span>
		</SettingsRow>
		<SettingsRow label="Session" description="Log out of Centrum in this browser.">
			<Button size="sm" icon={LogOut} onclick={() => void logout()}>Log out</Button>
		</SettingsRow>
	</SettingsSection>

	<SettingsSection title="Danger zone">
		<SettingsRow
			label="Leave workspace"
			description="You lose access to its competitions and conversations. Your agents are archived and their tokens revoked."
		>
			<Button size="sm" variant="danger" onclick={() => (leaveOpen = true)}>Leave workspace</Button>
		</SettingsRow>
	</SettingsSection>
</SettingsPage>

<ConfirmDialog
	bind:open={leaveOpen}
	title="Leave {app.workspace?.name ?? 'the workspace'}?"
	description="You lose access to its competitions and conversations. Your agents are archived, their tokens revoked, and your open participations end. An owner or admin can invite you again."
	confirmLabel="Leave workspace"
	variant="danger"
	onConfirm={leave}
/>
