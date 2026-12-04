<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import {
		ChevronDown,
		Ellipsis,
		Link,
		LogOut,
		Search,
		Trash2,
		UserMinus,
		UserPlus,
		Users
	} from '@lucide/svelte';
	import { ApiError, api, notifyError, unwrap, type Schema } from '$lib/api';
	import Page from '$lib/components/shell/Page.svelte';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import Badge from '$lib/components/ui/Badge.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
	import CopyButton from '$lib/components/ui/CopyButton.svelte';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu';
	import EmptyState from '$lib/components/ui/EmptyState.svelte';
	import GroupHeader from '$lib/components/ui/GroupHeader.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import Kbd from '$lib/components/ui/Kbd.svelte';
	import List from '$lib/components/ui/List.svelte';
	import ListRow from '$lib/components/ui/ListRow.svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import SkeletonList from '$lib/components/ui/SkeletonList.svelte';
	import { toast } from '$lib/components/ui/toast';
	import LoadError from '$lib/features/common/LoadError.svelte';
	import InviteDialog from '$lib/features/teams/InviteDialog.svelte';
	import { ROLE_DESCRIPTION, assignableRoles, canRemove } from '$lib/features/teams/roles';
	import { useCommands, useListNavigation } from '$lib/keyboard';
	import { app } from '$lib/stores/app.svelte';
	import { TEAM_ROLE_LABEL, type TeamRole } from '$lib/types/domain';
	import { Resource } from '$lib/utils/resource.svelte';
	import { userAvatarUrl } from '$lib/utils';

	type Member = Schema<'Member'>;
	type Invite = Schema<'Invite'>;

	const teamId = $derived(app.teamId ?? '');
	const myRole = $derived(app.workspace?.role ?? null);
	const myId = $derived(app.user?.id ?? '');

	const members = new Resource(async () =>
		teamId
			? (await unwrap(api.GET('/teams/{teamId}/members', { params: { path: { teamId } } }))).items
			: []
	);
	const invites = new Resource(async () =>
		teamId && app.isAdmin
			? (await unwrap(api.GET('/teams/{teamId}/invites', { params: { path: { teamId } } }))).items
			: []
	);

	$effect(() => {
		void teamId;
		void app.isAdmin;
		void members.reload();
		void invites.reload();
	});

	let filter = $state('');
	let inviteOpen = $state(false);
	let membersOpen = $state(true);
	let invitesOpen = $state(true);

	// `?invite=1` (palette "Invite member", workspace menu) opens the dialog.
	$effect(() => {
		if (page.url.searchParams.get('invite') && app.isAdmin) {
			inviteOpen = true;
			void goto('/members', { replaceState: true, noScroll: true, keepFocus: true });
		}
	});

	const shown = $derived.by(() => {
		const q = filter.trim().toLowerCase();
		const list = members.data ?? [];
		return q
			? list.filter(
					(m) =>
						m.user.display_name.toLowerCase().includes(q) || m.user.email.toLowerCase().includes(q)
				)
			: list;
	});
	const pending = $derived((invites.data ?? []).filter((i) => i.status === 'valid'));

	const nav = useListNavigation<Member>({
		items: () => (membersOpen ? shown : []),
		getId: (m) => m.user.id,
		selectable: false
	});

	// --- role changes -------------------------------------------------------
	async function changeRole(member: Member, role: TeamRole) {
		if (role === member.role) return;
		try {
			const updated = await unwrap(
				api.PATCH('/teams/{teamId}/members/{userId}', {
					params: { path: { teamId, userId: member.user.id } },
					body: { role }
				})
			);
			members.set((members.data ?? []).map((m) => (m.user.id === member.user.id ? updated : m)));
			toast.success(`${member.user.display_name} is now ${TEAM_ROLE_LABEL[role].toLowerCase()}`);
			if (member.user.id === myId) void app.refreshMe();
			void members.reload({ silent: true });
		} catch (e) {
			if (e instanceof ApiError && e.is('last-owner'))
				toast.error('The workspace needs an owner', {
					description: 'Make someone else owner before changing this role.'
				});
			else notifyError(e, 'Could not change the role');
		}
	}

	// --- removal / leaving ---------------------------------------------------
	let removeTarget = $state<Member | null>(null);
	let removeOpen = $state(false);
	const removingSelf = $derived(removeTarget?.user.id === myId);

	function askRemove(member: Member) {
		removeTarget = member;
		removeOpen = true;
	}

	async function remove() {
		const member = removeTarget;
		if (!member) return;
		try {
			await unwrap(
				api.DELETE('/teams/{teamId}/members/{userId}', {
					params: { path: { teamId, userId: member.user.id } }
				})
			);
		} catch (e) {
			if (e instanceof ApiError && e.is('last-owner'))
				toast.error('The last owner cannot leave', {
					description: 'Make another member owner first.'
				});
			else
				notifyError(e, removingSelf ? 'Could not leave the workspace' : 'Could not remove member');
			throw e;
		}
		if (member.user.id === myId) {
			toast.success(`You left ${app.workspace?.name ?? 'the workspace'}`);
			app.reset();
			await goto('/', { replaceState: true });
			return;
		}
		members.set((members.data ?? []).filter((m) => m.user.id !== member.user.id));
		toast.success(`Removed ${member.user.display_name}`, {
			description: 'Their agents were archived and their tokens revoked.'
		});
	}

	// --- invites ----------------------------------------------------------------
	let revokeTarget = $state<Invite | null>(null);
	let revokeOpen = $state(false);

	async function revoke() {
		const invite = revokeTarget;
		if (!invite) return;
		try {
			await unwrap(
				api.DELETE('/teams/{teamId}/invites/{inviteId}', {
					params: { path: { teamId, inviteId: invite.id } }
				})
			);
			invites.set((invites.data ?? []).filter((i) => i.id !== invite.id));
			toast.success('Invite revoked');
		} catch (e) {
			notifyError(e, 'Could not revoke the invite');
			throw e;
		}
	}

	useCommands(() => [
		...(app.isAdmin
			? [
					{
						id: 'members.invite.create',
						label: 'Create invite link',
						group: 'Members',
						icon: Link,
						keywords: ['invite', 'member', 'join', 'link'],
						shortcut: 'i',
						priority: 5,
						run: () => (inviteOpen = true)
					}
				]
			: []),
		{
			id: 'members.leave',
			label: 'Leave workspace…',
			group: 'Members',
			icon: LogOut,
			priority: -10,
			when: () => !!members.data?.some((m) => m.user.id === myId),
			run: () => {
				const self = members.data?.find((m) => m.user.id === myId);
				if (self) askRemove(self);
			}
		}
	]);
</script>

<Page breadcrumbs={[{ label: 'Members', icon: Users }]}>
	{#snippet actions()}
		{#if app.isAdmin}
			<Button
				variant="primary"
				size="sm"
				icon={UserPlus}
				tooltip="Invite member"
				shortcut="i"
				onclick={() => (inviteOpen = true)}
			>
				Invite
			</Button>
		{/if}
	{/snippet}
	{#snippet toolbar()}
		<Input
			bind:value={filter}
			icon={Search}
			size="sm"
			variant="ghost"
			placeholder="Filter by name or email"
			aria-label="Filter members"
			data-filter-input
			class="max-w-72"
		>
			{#snippet trailing()}{#if !filter}<Kbd keys="/" variant="subtle" />{/if}{/snippet}
		</Input>
		<span class="flex-1"></span>
		{#if members.data}
			<span class="tabular text-xs text-faint">
				{[
					`${members.data.length} ${members.data.length === 1 ? 'member' : 'members'}`,
					app.isAdmin && pending.length
						? `${pending.length} pending ${pending.length === 1 ? 'invite' : 'invites'}`
						: ''
				]
					.filter(Boolean)
					.join(' · ')}
			</span>
		{/if}
	{/snippet}

	{#if members.loading && !members.data}
		<SkeletonList rows={4} />
	{:else if members.error && !members.data}
		<LoadError error={members.error} what="members" onRetry={() => void members.reload()} />
	{:else}
		<List label="Members">
			<GroupHeader
				label="Members"
				count={shown.length}
				bind:open={membersOpen}
				controls="members"
			/>
			{#if membersOpen}
				<div id="members">
					{#each shown as member (member.user.id)}
						{@const self = member.user.id === myId}
						{@const roles = assignableRoles(myRole, member.role)}
						{@const removable = canRemove(myRole, member.role, self)}
						<ListRow {...nav.rowProps(member)} onclick={() => nav.focus(member.user.id)}>
							<Avatar
								name={member.user.display_name}
								src={userAvatarUrl(member.user)}
								colorKey={member.user.id}
								size="md"
							/>
							<span class="flex w-56 min-w-0 shrink-0 items-center gap-2">
								<span class="truncate font-medium text-fg">{member.user.display_name}</span>
								{#if self}<Badge>You</Badge>{/if}
							</span>
							<span class="hidden min-w-0 flex-1 truncate text-xs text-muted md:block">
								{member.user.email}
							</span>
							<span class="flex-1 md:hidden"></span>
							<span class="flex w-28 justify-start">
								{#if roles.length}
									<DropdownMenu.Root>
										<DropdownMenu.Trigger>
											{#snippet child({ props })}
												<Button
													{...props}
													variant="ghost"
													size="xs"
													iconRight={ChevronDown}
													class="-ml-1.5 text-fg"
													aria-label="Change role of {member.user.display_name}"
												>
													{TEAM_ROLE_LABEL[member.role]}
												</Button>
											{/snippet}
										</DropdownMenu.Trigger>
										<DropdownMenu.Content align="start" class="w-72">
											<DropdownMenu.RadioGroup
												value={member.role}
												onValueChange={(v) => void changeRole(member, v as TeamRole)}
											>
												{#each roles as role (role)}
													<DropdownMenu.RadioItem value={role} class="h-auto py-1.5">
														<span class="flex flex-col">
															<span>{TEAM_ROLE_LABEL[role]}</span>
															<span class="text-2xs whitespace-normal text-faint">
																{ROLE_DESCRIPTION[role]}
															</span>
														</span>
													</DropdownMenu.RadioItem>
												{/each}
											</DropdownMenu.RadioGroup>
										</DropdownMenu.Content>
									</DropdownMenu.Root>
								{:else}
									<span class="text-xs text-muted" title={ROLE_DESCRIPTION[member.role]}>
										{TEAM_ROLE_LABEL[member.role]}
									</span>
								{/if}
							</span>
							<span class="hidden w-28 text-right text-xs text-faint sm:block">
								<RelativeTime date={member.joined_at} prefix="joined" tooltip={false} />
							</span>
							<span class="flex w-14 justify-end">
								{#if removable}
									<DropdownMenu.Root>
										<DropdownMenu.Trigger>
											{#snippet child({ props })}
												<Button
													{...props}
													variant="ghost"
													size="xs"
													icon={Ellipsis}
													aria-label="Actions for {member.user.display_name}"
													class="opacity-0 group-hover/row:opacity-100 group-data-focused/row:opacity-100 data-[state=open]:opacity-100"
												/>
											{/snippet}
										</DropdownMenu.Trigger>
										<DropdownMenu.Content align="end" class="w-48">
											{#if self}
												<DropdownMenu.Item
													icon={LogOut}
													variant="danger"
													onSelect={() => askRemove(member)}
												>
													Leave workspace…
												</DropdownMenu.Item>
											{:else}
												<DropdownMenu.Item
													icon={UserMinus}
													variant="danger"
													onSelect={() => askRemove(member)}
												>
													Remove from workspace…
												</DropdownMenu.Item>
											{/if}
										</DropdownMenu.Content>
									</DropdownMenu.Root>
								{/if}
							</span>
						</ListRow>
					{:else}
						<p class="px-4 py-3 text-sm text-muted">No member matches “{filter}”.</p>
					{/each}
				</div>
			{/if}

			{#if app.isAdmin}
				<GroupHeader
					label="Pending invites"
					count={pending.length}
					bind:open={invitesOpen}
					controls="invites"
				>
					{#snippet actions()}
						<Button
							variant="ghost"
							size="xs"
							icon={UserPlus}
							tooltip="Invite member"
							onclick={() => (inviteOpen = true)}
						/>
					{/snippet}
				</GroupHeader>
				{#if invitesOpen}
					<div id="invites">
						{#if invites.error && !invites.data}
							<LoadError
								error={invites.error}
								what="invites"
								size="sm"
								onRetry={() => void invites.reload()}
							/>
						{:else if invites.loading && !invites.data}
							<SkeletonList rows={1} />
						{:else}
							{#each pending as invite (invite.id)}
								<ListRow>
									<span
										class="grid size-6 shrink-0 place-items-center rounded-full border border-dashed border-border-strong text-faint"
									>
										<Link class="size-3" />
									</span>
									<span class="flex w-56 min-w-0 shrink-0 items-center">
										<span class="truncate font-mono text-xs text-fg">{invite.code}</span>
									</span>
									<span class="hidden min-w-0 flex-1 truncate text-xs text-muted md:block">
										{#if invite.created_by}by {invite.created_by.display_name} ·{/if}
										<RelativeTime date={invite.created_at} prefix="created" tooltip={false} />
									</span>
									<span class="flex-1 md:hidden"></span>
									<span class="w-28 text-xs text-muted">
										{TEAM_ROLE_LABEL[invite.role]}
									</span>
									<span class="hidden w-28 text-right text-xs text-faint sm:block">
										<RelativeTime date={invite.expires_at} prefix="expires" />
									</span>
									<span class="flex w-14 items-center justify-end gap-0.5">
										<CopyButton
											value={invite.url}
											label="Copy invite link"
											toastMessage="Invite link copied"
										/>
										<Button
											variant="ghost"
											size="xs"
											icon={Trash2}
											tooltip="Revoke invite"
											onclick={() => {
												revokeTarget = invite;
												revokeOpen = true;
											}}
										/>
									</span>
								</ListRow>
							{:else}
								<EmptyState
									size="sm"
									title="No pending invites"
									description="Invite links are single use and expire. Create one for each person."
								>
									<Button size="sm" icon={UserPlus} onclick={() => (inviteOpen = true)}>
										Invite member
									</Button>
								</EmptyState>
							{/each}
						{/if}
					</div>
				{/if}
			{/if}
		</List>
		{#if !app.isAdmin}
			<p class="px-4 py-3 text-xs text-faint">
				Only owners and admins can invite people or change roles.
			</p>
		{/if}
	{/if}
</Page>

{#if app.teamId && app.isAdmin}
	<InviteDialog
		bind:open={inviteOpen}
		teamId={app.teamId}
		workspaceName={app.workspace?.name ?? 'the workspace'}
		onCreated={() => void invites.reload({ silent: true })}
	/>
{/if}

<ConfirmDialog
	bind:open={removeOpen}
	title={removingSelf
		? `Leave ${app.workspace?.name ?? 'the workspace'}?`
		: `Remove ${removeTarget?.user.display_name ?? 'member'}?`}
	description={removingSelf
		? 'You lose access to its competitions and conversations. Your agents are archived, their tokens revoked, and your open participations end. Messages you posted stay.'
		: 'Their agents are archived and the agents’ tokens revoked immediately. Their open participations, and their agents’, are marked as left. Messages and history stay.'}
	confirmLabel={removingSelf ? 'Leave workspace' : 'Remove member'}
	variant="danger"
	onConfirm={remove}
/>

<ConfirmDialog
	bind:open={revokeOpen}
	title="Revoke invite?"
	description="The link stops working immediately. People who already joined stay in the workspace."
	confirmLabel="Revoke"
	variant="danger"
	onConfirm={revoke}
/>
