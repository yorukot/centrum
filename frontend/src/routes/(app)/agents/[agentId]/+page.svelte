<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { untrack } from 'svelte';
	import {
		Archive,
		ArchiveRestore,
		Bot,
		Copy,
		Download,
		Ellipsis,
		FileText,
		Flag,
		GlobeLock,
		KeyRound,
		MessageSquareText,
		Network,
		Pencil,
		Plus,
		RefreshCw,
		ShieldAlert
	} from '@lucide/svelte';
	import { api, realtime, unwrap, notifyError, type Schema } from '$lib/api';
	import ChallengeStatusIcon from '$lib/components/domain/ChallengeStatusIcon.svelte';
	import FreshnessIndicator from '$lib/components/domain/FreshnessIndicator.svelte';
	import HealthBadge from '$lib/components/domain/HealthBadge.svelte';
	import ReportedStatusBadge from '$lib/components/domain/ReportedStatusBadge.svelte';
	import Page from '$lib/components/shell/Page.svelte';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import Badge from '$lib/components/ui/Badge.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu';
	import EmptyState from '$lib/components/ui/EmptyState.svelte';
	import ListRow from '$lib/components/ui/ListRow.svelte';
	import PropertyGroup from '$lib/components/ui/PropertyGroup.svelte';
	import PropertyRow from '$lib/components/ui/PropertyRow.svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';
	import SkeletonList from '$lib/components/ui/SkeletonList.svelte';
	import { toast } from '$lib/components/ui/toast';
	import LoadError from '$lib/features/common/LoadError.svelte';
	import AddWorkersDialog from '$lib/features/agents/AddWorkersDialog.svelte';
	import AgentFormDialog from '$lib/features/agents/AgentFormDialog.svelte';
	import AgentsMdBlock from '$lib/features/agents/AgentsMdBlock.svelte';
	import DefaultPromptNote from '$lib/features/agents/DefaultPromptNote.svelte';
	import CreateTokenDialog from '$lib/features/agents/CreateTokenDialog.svelte';
	import RotateTokenDialog from '$lib/features/agents/RotateTokenDialog.svelte';
	import SupervisorThread from '$lib/features/agents/SupervisorThread.svelte';
	import SupervisorWorkers from '$lib/features/agents/SupervisorWorkers.svelte';
	import TokenCreatedDialog from '$lib/features/agents/TokenCreatedDialog.svelte';
	import TokenRow from '$lib/features/agents/TokenRow.svelte';
	import { copyFullAgentsMd, generateAgentsMd } from '$lib/features/agents/bulk';
	import {
		canManageAgent,
		isOwnAgent,
		downloadText,
		tokenState,
		type Agent,
		type AgentToken,
		type AgentTokenCreated
	} from '$lib/features/agents/agents';
	import {
		fleetSummary,
		isSupervisor,
		listSupervisorWorkers,
		type SupervisorMessage
	} from '$lib/features/agents/supervisors';
	import { TUNNEL_KIND_LABEL, listTunnels } from '$lib/features/competitions/tunnel';
	import { useCommands } from '$lib/keyboard/commands.svelte';
	import { useListNavigation } from '$lib/keyboard/list-navigation.svelte';
	import { useShortcut } from '$lib/keyboard/shortcuts.svelte';
	import { app } from '$lib/stores/app.svelte';
	import { copyText, debounce, formatAbsolute, formatDuration, userAvatarUrl } from '$lib/utils';
	import { Resource } from '$lib/utils/resource.svelte';

	type Participation = Schema<'AgentParticipation'>;

	const agentId = $derived(page.params.agentId ?? '');

	const agent = new Resource(() =>
		unwrap(api.GET('/agents/{agentId}', { params: { path: { agentId } } }))
	);
	const participations = new Resource(async () => {
		const list = await unwrap(
			api.GET('/agents/{agentId}/challenges', {
				params: { path: { agentId }, query: { include_left: true } }
			})
		);
		return list.items;
	});
	const tokens = new Resource(async () => {
		const list = await unwrap(
			api.GET('/agents/{agentId}/tokens', { params: { path: { agentId } } })
		);
		return list.items;
	});
	const agentsMd = new Resource(() =>
		unwrap(api.GET('/agents/{agentId}/agents-md', { params: { path: { agentId } } }))
	);
	/** A supervisor's active workers. */
	const workers = new Resource(() => listSupervisorWorkers(agentId));
	/**
	 * A supervisor's tunnels: one list request per active competition, kept to this
	 * supervisor's (an archived competition's tunnels aren't handed to it either).
	 */
	const tunnels = new Resource(async () => {
		const lists = await Promise.all(
			app.competitions.map(async (competition) => {
				const items = await listTunnels(competition.id);
				return items
					.filter((t) => t.supervisor?.id === agentId)
					.map((tunnel) => ({ tunnel, competition }));
			})
		);
		return lists.flat();
	});
	/** A supervised worker's supervisor (its name, and whether it is archived). */
	const supervisorOf = new Resource(() => {
		const id = agent.data?.supervisor_id;
		return id
			? unwrap(api.GET('/agents/{agentId}', { params: { path: { agentId: id } } }))
			: Promise.resolve(null);
	});

	// The GET returns the full file with the token when it can (`includes_credentials`), else
	// the template without credentials. Missing on an older server: treat as false.
	const withCredentials = $derived(agentsMd.data?.includes_credentials === true);
	const agentsMdLabel = $derived(withCredentials ? 'AGENTS.md' : 'AGENTS.md template');

	const current = $derived(agent.data);
	const manageable = $derived(!!current && canManageAgent(current));
	// Only the owner may get the AGENTS.md or issue tokens (403 for anyone else, admins too);
	// admins still see and revoke tokens and edit, archive or restore the agent.
	const own = $derived(!!current && isOwnAgent(current));
	function reloadAgentsMd() {
		if (own) void agentsMd.reload({ silent: true });
	}
	const archived = $derived(!!current?.archived_at);
	const supervisor = $derived(!!current && isSupervisor(current));
	const kindLabel = $derived(supervisor ? 'supervisor' : 'agent');

	// Reload everything when the route changes; manager-only data once we know the rights.
	$effect(() => {
		void agentId;
		agent.clear();
		participations.clear();
		tokens.clear();
		agentsMd.clear();
		workers.clear();
		tunnels.clear();
		supervisorOf.clear();
		void agent.reload();
		void participations.reload();
	});

	// Kind-specific data once the agent is known: a supervisor's workers, a worker's supervisor.
	let kindDataFor = '';
	$effect(() => {
		if (!current || kindDataFor === current.id) return;
		kindDataFor = current.id;
		untrack(() => {
			if (isSupervisor(current)) {
				void workers.reload();
				void tunnels.reload();
			} else if (current.supervisor_id) void supervisorOf.reload();
		});
	});

	// Live: health and fleet changes, moves, and the supervisor's reports.
	const refreshWorkers = debounce(() => void workers.reload({ silent: true }), 400);
	function agentUpdated(next: Agent) {
		if (next.id === agentId) agent.set(next);
		if (next.id === current?.supervisor_id) supervisorOf.set(next);
		if (!supervisor || next.supervisor_id !== agentId) return;
		const list = workers.data;
		const known = list?.find((w) => w.id === next.id);
		// Health or a rename: in place. A new or archived worker changes the set: reload.
		if (list && known && !next.archived_at)
			workers.set(list.map((w) => (w.id === next.id ? next : w)));
		else refreshWorkers();
	}
	function reportPosted(message: SupervisorMessage) {
		const self = agent.data;
		if (!self?.fleet || message.supervisor_id !== self.id || message.sender_kind !== 'supervisor')
			return;
		agent.set({ ...self, fleet: { ...self.fleet, last_report_at: message.created_at } });
	}
	$effect(() => {
		const offs = [
			realtime.on('agent.updated', (e) => agentUpdated(e.data.agent)),
			realtime.on('agent.assigned', (e) => {
				if (e.data.agent_id === agentId) void agent.reload({ silent: true });
				else if (supervisor && workers.data?.some((w) => w.id === e.data.agent_id))
					refreshWorkers();
			}),
			realtime.on('supervisor.message.created', (e) => reportPosted(e.data.message)),
			realtime.onReconnect(() => {
				void agent.reload({ silent: true });
				if (supervisor) {
					refreshWorkers();
					void tunnels.reload({ silent: true });
				}
			})
		];
		return () => {
			offs.forEach((off) => off());
			refreshWorkers.cancel();
		};
	});

	/** Workers and windows, from the loaded workers (the agent's own count until then). */
	const fleet = $derived.by(() => {
		const list = workers.data;
		if (!list) return null;
		const perChallenge: Record<string, number> = {};
		for (const w of list)
			if (w.assignment)
				perChallenge[w.assignment.challenge_id] =
					(perChallenge[w.assignment.challenge_id] ?? 0) + 1;
		return fleetSummary(Object.values(perChallenge));
	});
	const workerCount = $derived(workers.data?.length ?? current?.fleet?.worker_count ?? 0);

	let addWorkersOpen = $state(false);
	let threadInput = $state<HTMLTextAreaElement | null>(null);
	const canInstruct = $derived(supervisor && own && !archived);
	/** After adding, moving or archiving workers: the panel and the counts. */
	function workersChanged() {
		void workers.reload({ silent: true });
		void agent.reload({ silent: true });
	}

	let managerDataFor = '';
	$effect(() => {
		if (!current || !manageable || managerDataFor === current.id) return;
		managerDataFor = current.id;
		void tokens.reload();
		if (own) void agentsMd.reload();
	});

	const activeTokens = $derived((tokens.data ?? []).filter((t) => tokenState(t) === 'active'));
	const inactiveTokens = $derived((tokens.data ?? []).filter((t) => tokenState(t) !== 'active'));
	const currentParticipations = $derived(
		(participations.data ?? []).filter((p) => !p.participant.left_at)
	);
	const pastParticipations = $derived(
		(participations.data ?? []).filter((p) => !!p.participant.left_at)
	);
	const orderedParticipations = $derived([...currentParticipations, ...pastParticipations]);

	const nav = useListNavigation<Participation>({
		items: () => orderedParticipations,
		getId: (p) => p.participant.id,
		onOpen: (p) => goto(participationHref(p)),
		selectable: false
	});

	function participationHref(p: Participation): string {
		return `/challenges/${p.challenge.id}/agents/${agentId}`;
	}

	// Dialog state
	let editOpen = $state(false);
	let createTokenOpen = $state(false);
	let tokenCreatedOpen = $state(false);
	let createdToken = $state<AgentTokenCreated | null>(null);
	let rotateOpen = $state(false);
	let revokeTarget = $state<AgentToken | null>(null);
	let revokeOpen = $state(false);
	let archiveOpen = $state(false);
	let showInactive = $state(false);

	// A new token changes the AGENTS.md (it now carries that token): refresh it in place.
	function tokenCreated(result: AgentTokenCreated) {
		createdToken = result;
		tokenCreatedOpen = true;
		void tokens.reload({ silent: true });
		void agent.reload({ silent: true });
		reloadAgentsMd();
	}

	function rotated() {
		void tokens.reload({ silent: true });
		void agent.reload({ silent: true });
		reloadAgentsMd();
	}

	// "Generate AGENTS.md": a new token without revoking the others (a running agent keeps
	// working); the section then shows the full file.
	let generating = $state(false);
	function showGenerated(created: AgentTokenCreated) {
		agentsMd.set({
			filename: agentsMd.data?.filename ?? 'AGENTS.md',
			content: created.agents_md,
			includes_credentials: true,
			env_file: created.env_file,
			default_prompt: created.default_prompt
		});
		void tokens.reload({ silent: true });
		void agent.reload({ silent: true });
	}
	async function generate() {
		if (!current || generating) return;
		generating = true;
		try {
			showGenerated(await generateAgentsMd(current.id));
			toast.success('AGENTS.md generated', {
				description: 'With a new token. Older tokens stay active.'
			});
		} catch (e) {
			notifyError(e, 'Could not generate the AGENTS.md');
		} finally {
			generating = false;
		}
	}

	function askRevoke(token: AgentToken) {
		revokeTarget = token;
		revokeOpen = true;
	}

	async function revoke() {
		const token = revokeTarget;
		if (!token) return;
		try {
			await unwrap(
				api.DELETE('/agents/{agentId}/tokens/{tokenId}', {
					params: { path: { agentId, tokenId: token.id } }
				})
			);
			toast.success(`Revoked ${token.name || token.token_prefix}`);
			void tokens.reload({ silent: true });
			void agent.reload({ silent: true });
			reloadAgentsMd();
		} catch (e) {
			notifyError(e, 'Could not revoke the token');
			throw e;
		}
	}

	async function setArchived(value: boolean) {
		try {
			const next = await unwrap(
				api.PATCH('/agents/{agentId}', {
					params: { path: { agentId } },
					body: { archived: value }
				})
			);
			agent.set(next);
			toast.success(value ? `Archived ${next.name}` : `Restored ${next.name}`);
			void tokens.reload({ silent: true });
			void participations.reload({ silent: true });
			reloadAgentsMd();
		} catch (e) {
			notifyError(e, value ? 'Could not archive the agent' : 'Could not restore the agent');
			throw e;
		}
	}

	function saved(next: Agent) {
		agent.set(next);
		reloadAgentsMd();
	}

	// "Copy AGENTS.md": the full file with the token; without stored credentials this
	// generates it first (new token, older ones stay), and the section shows it.
	async function copyAgentsMd() {
		if (!current) return;
		const md = agentsMd.data;
		if (md?.includes_credentials === true) {
			if (await copyText(md.content)) toast.success('AGENTS.md copied');
			return;
		}
		if (archived) {
			if (md && (await copyText(md.content))) toast.success('AGENTS.md template copied');
			return;
		}
		const result = await copyFullAgentsMd(current);
		if (result?.created) showGenerated(result.created);
	}

	async function downloadAgentsMd() {
		const md = agentsMd.data ?? (await agentsMd.reload());
		if (md) downloadText(md.filename, md.content);
	}

	useCommands(() => {
		if (!current) return [];
		const group = `Agent · ${current.name}`;
		return [
			{
				id: 'agent.token.create',
				label: 'Create token',
				group,
				icon: KeyRound,
				keywords: ['api token', 'secret', 'agents.md'],
				priority: 10,
				when: () => own && !archived,
				run: () => (createTokenOpen = true)
			},
			{
				id: 'agent.token.rotate',
				label: 'Rotate token',
				group,
				icon: RefreshCw,
				keywords: ['regenerate', 'revoke', 'new token', 'agents.md', 'paste'],
				priority: 10,
				when: () => own && !archived,
				run: () => (rotateOpen = true)
			},
			{
				id: 'agent.agents-md.copy',
				label: archived ? `Copy ${agentsMdLabel}` : 'Copy AGENTS.md',
				group,
				icon: Copy,
				keywords: ['instructions', 'token', 'credentials', 'paste'],
				priority: 9,
				when: () => own,
				run: copyAgentsMd
			},
			{
				id: 'agent.agents-md.download',
				label: `Download ${agentsMdLabel}`,
				group,
				icon: Download,
				priority: 8,
				when: () => own,
				run: downloadAgentsMd
			},
			{
				id: 'supervisor.add-workers',
				label: 'Add workers',
				group,
				icon: Bot,
				keywords: ['new workers', 'fleet', 'launch'],
				priority: 10,
				when: () => supervisor && own && !archived,
				run: () => (addWorkersOpen = true)
			},
			{
				id: 'supervisor.instruct',
				label: `Give ${current.name} an instruction`,
				group,
				icon: MessageSquareText,
				keywords: ['message', 'thread', 'tell', 'instruction'],
				priority: 10,
				when: () => canInstruct,
				run: () => threadInput?.focus()
			},
			{
				id: 'agent.edit',
				label: `Edit ${kindLabel}`,
				group,
				icon: Pencil,
				keywords: ['rename', 'harness', 'model'],
				priority: 7,
				when: () => manageable,
				run: () => (editOpen = true)
			},
			{
				id: 'agent.archive',
				label: archived ? `Restore ${kindLabel}` : `Archive ${kindLabel}`,
				group,
				icon: archived ? ArchiveRestore : Archive,
				keywords: ['delete', 'disable', 'revoke'],
				priority: 6,
				when: () => manageable,
				run: () => (archived ? setArchived(false) : (archiveOpen = true))
			}
		];
	});

	useShortcut({
		id: 'supervisor:instruct',
		keys: 'c',
		description: 'Write an instruction',
		group: 'Supervisor',
		when: () => canInstruct,
		handler: () => threadInput?.focus()
	});
</script>

<Page
	title={current?.name ?? 'Agent'}
	breadcrumbs={[
		{ label: 'Agents', href: '/agents', icon: Bot },
		{ label: current?.name ?? 'Agent' }
	]}
>
	{#snippet actions()}
		{#if current && manageable}
			{#if supervisor && own && !archived}
				<Button
					size="sm"
					icon={Bot}
					tooltip="Create more workers for {current.name} to launch"
					onclick={() => (addWorkersOpen = true)}
				>
					Add workers
				</Button>
			{/if}
			{#if !archived && own}
				<Button
					size="sm"
					variant="ghost"
					icon={Copy}
					tooltip="Copy the full AGENTS.md with this {kindLabel}'s token"
					onclick={() => void copyAgentsMd()}
				>
					Copy AGENTS.md
				</Button>
				{#if current.active_token_count > 0}
					<Button size="sm" icon={RefreshCw} onclick={() => (rotateOpen = true)}>
						Rotate token
					</Button>
				{:else}
					<Button size="sm" icon={Plus} onclick={() => (createTokenOpen = true)}>
						Create token
					</Button>
				{/if}
			{/if}
			<DropdownMenu.Root>
				<DropdownMenu.Trigger>
					{#snippet child({ props })}
						<Button
							{...props}
							variant="ghost"
							size="sm"
							icon={Ellipsis}
							aria-label="Agent actions"
						/>
					{/snippet}
				</DropdownMenu.Trigger>
				<DropdownMenu.Content align="end" class="w-56">
					<DropdownMenu.Item icon={Pencil} onSelect={() => (editOpen = true)}>
						Edit {kindLabel}
					</DropdownMenu.Item>
					{#if own}
						{#if !archived}
							<DropdownMenu.Item icon={RefreshCw} onSelect={() => (rotateOpen = true)}>
								Rotate token
							</DropdownMenu.Item>
							<DropdownMenu.Item icon={Plus} onSelect={() => (createTokenOpen = true)}>
								Create another token
							</DropdownMenu.Item>
						{/if}
						<DropdownMenu.Item icon={Copy} onSelect={() => void copyAgentsMd()}>
							{archived ? `Copy ${agentsMdLabel}` : 'Copy AGENTS.md'}
						</DropdownMenu.Item>
						<DropdownMenu.Item icon={Download} onSelect={() => void downloadAgentsMd()}>
							Download {agentsMdLabel}
						</DropdownMenu.Item>
					{/if}
					<DropdownMenu.Separator />
					{#if archived}
						<DropdownMenu.Item icon={ArchiveRestore} onSelect={() => void setArchived(false)}>
							Restore {kindLabel}
						</DropdownMenu.Item>
					{:else}
						<DropdownMenu.Item
							variant="danger"
							icon={Archive}
							onSelect={() => (archiveOpen = true)}
						>
							Archive {kindLabel}…
						</DropdownMenu.Item>
					{/if}
				</DropdownMenu.Content>
			</DropdownMenu.Root>
		{/if}
	{/snippet}

	{#snippet aside()}
		{#if current}
			<div class="flex flex-col gap-5 px-4 py-4">
				<PropertyGroup title="Properties">
					<PropertyRow label="Status">
						{#if archived}
							<Badge icon={Archive}>Archived</Badge>
						{:else}
							<Badge tone="success" dot>Active</Badge>
						{/if}
					</PropertyRow>
					<PropertyRow label="Last seen">
						<FreshnessIndicator
							freshness={current.freshness}
							lastSeenAt={current.last_seen_at}
							size="md"
						/>
					</PropertyRow>
					<PropertyRow label="Owner">
						<Avatar
							name={current.owner.display_name}
							src={userAvatarUrl(current.owner)}
							colorKey={current.owner.id}
							size="xs"
						/>
						<span class="truncate">{current.owner.display_name}</span>
					</PropertyRow>
					<PropertyRow label="Harness">
						{#if current.harness}
							<span class="truncate font-mono text-xs">{current.harness}</span>
						{:else}
							<span class="text-faint">Not set</span>
						{/if}
					</PropertyRow>
					<PropertyRow label="Model">
						{#if current.model}
							<span class="truncate font-mono text-xs">{current.model}</span>
						{:else}
							<span class="text-faint">Not set</span>
						{/if}
					</PropertyRow>
				</PropertyGroup>
				{#if supervisor}
					<PropertyGroup title="Fleet">
						<PropertyRow label="Workers">
							<span class="tabular">{workerCount}</span>
							<span class="text-faint">active</span>
						</PropertyRow>
						{#if fleet}
							<PropertyRow label="Windows">
								<span class="tabular">{fleet.windows}</span>
								<span class="text-faint">in tmux</span>
							</PropertyRow>
						{/if}
						<PropertyRow label="Last report">
							{#if current.fleet?.last_report_at}
								<RelativeTime date={current.fleet.last_report_at} format="long" />
							{:else}
								<span class="text-faint">None yet</span>
							{/if}
						</PropertyRow>
						<PropertyRow label="Tokens">
							<span class="tabular">{current.active_token_count}</span>
							<span class="text-faint">active</span>
						</PropertyRow>
						<PropertyRow label="Created">
							<RelativeTime date={current.created_at} format="long" />
						</PropertyRow>
						{#if current.archived_at}
							<PropertyRow label="Archived">
								<RelativeTime date={current.archived_at} format="long" />
							</PropertyRow>
						{/if}
					</PropertyGroup>
					<p class="text-2xs leading-4 text-faint">
						Freshness comes from the supervisor's API requests. Worker health is what the supervisor
						reports from its tmux panes: Centrum runs nothing and sees no process.
					</p>
				{:else}
					<PropertyGroup title="Activity">
						{#if current.supervisor_id}
							{@const boss = supervisorOf.data}
							<PropertyRow label="Supervisor">
								{#if boss}
									<a
										href="/agents/{boss.id}"
										class="flex min-w-0 items-center gap-1.5 hover:underline"
									>
										<Network class="size-3.5 shrink-0 text-faint" />
										<span class="truncate">{boss.name}</span>
									</a>
								{:else}
									<span class="text-faint">—</span>
								{/if}
							</PropertyRow>
							{#if !archived}
								<PropertyRow label="Health">
									<HealthBadge
										health={current.health}
										unsupervised={!!boss?.archived_at}
										supervisorName={boss?.name}
										showEmpty
									/>
								</PropertyRow>
							{/if}
						{/if}
						<PropertyRow label="Assigned to">
							{#if current.assignment}
								<a
									href="/challenges/{current.assignment.challenge_id}"
									class="flex min-w-0 items-center gap-1.5 hover:underline"
									title="{current.assignment.challenge_name} · {current.assignment
										.competition_name}"
								>
									<Flag class="size-3.5 shrink-0 text-faint" />
									<span class="truncate">{current.assignment.challenge_name}</span>
								</a>
							{:else}
								<span class="text-faint">Not assigned</span>
							{/if}
						</PropertyRow>
						<PropertyRow label="Challenges">
							<span class="tabular">{current.current_participation_count}</span>
							<span class="text-faint">current</span>
						</PropertyRow>
						<PropertyRow label="Tokens">
							<span class="tabular">{current.active_token_count}</span>
							<span class="text-faint">active</span>
						</PropertyRow>
						<PropertyRow label="Created">
							<RelativeTime date={current.created_at} format="long" />
						</PropertyRow>
						{#if current.archived_at}
							<PropertyRow label="Archived">
								<RelativeTime date={current.archived_at} format="long" />
							</PropertyRow>
						{/if}
					</PropertyGroup>
					<p class="text-2xs leading-4 text-faint">
						Freshness comes from the agent's API requests. Centrum does not run or monitor agents,
						so a stale agent may still be working without contacting it.
					</p>
				{/if}
			</div>
		{/if}
	{/snippet}

	{#if agent.loading && !current}
		<div class="mx-auto flex w-full max-w-3xl flex-col gap-6 px-8 pt-10">
			<div class="flex items-center gap-3">
				<Skeleton class="size-10 rounded-lg" />
				<div class="flex flex-col gap-2">
					<Skeleton class="h-5 w-48" />
					<Skeleton class="h-3.5 w-72" />
				</div>
			</div>
			<SkeletonList rows={4} />
		</div>
	{:else if agent.error && !current}
		<LoadError error={agent.error} what="this agent" onRetry={() => void agent.reload()} />
	{:else if current}
		<div class="mx-auto flex w-full max-w-3xl flex-col gap-9 px-8 pt-9 pb-16">
			<header class="flex items-start gap-3.5">
				<Avatar name={current.name} kind="agent" colorKey={current.id} size="xl" />
				<div class="flex min-w-0 flex-1 flex-col gap-1">
					<div class="flex items-center gap-2">
						<h1 class="truncate text-xl font-semibold tracking-[-0.014em] text-fg">
							{current.name}
						</h1>
						{#if archived}<Badge icon={Archive}>Archived</Badge>{/if}
					</div>
					<p class="text-sm text-muted">
						{#if supervisor}
							Supervisor owned by {current.owner.display_name}: it launches and watches workers on
							their machine
						{:else}
							Agent identity owned by {current.owner.display_name}
						{/if}
					</p>
					{#if current.description}
						<p class="mt-1.5 text-sm text-fg">{current.description}</p>
					{/if}
				</div>
			</header>

			{#if archived}
				<div
					class="flex items-start gap-2.5 rounded-md border border-border bg-bg-subtle px-3 py-2.5 text-xs text-muted"
				>
					<Archive class="mt-px size-4 shrink-0 text-faint" />
					<p>
						{#if supervisor}
							This supervisor is archived: its tokens were revoked. Its workers keep their tokens
							and assignments, but no one reports their health now.
						{:else}
							This agent is archived: its tokens were revoked and its participations ended. Its
							messages and history are kept.
						{/if}
						{#if own}Restore it and create a new token to reconnect it.{/if}
					</p>
				</div>
			{/if}

			{#if supervisor}
				<!-- Workers, one group per challenge (its tmux windows) -->
				<section class="flex flex-col gap-2">
					<div class="flex h-7 items-center gap-2">
						<Bot class="size-4 text-faint" />
						<h2 class="text-sm font-medium text-fg">Workers</h2>
						{#if fleet}
							<span class="tabular text-xs text-faint">{fleet.text}</span>
						{/if}
						<span class="flex-1"></span>
						{#if own && !archived}
							<Button variant="ghost" size="xs" icon={Plus} onclick={() => (addWorkersOpen = true)}>
								Add workers
							</Button>
						{/if}
					</div>
					<SupervisorWorkers
						supervisor={current}
						workers={workers.data}
						loading={workers.loading}
						error={workers.error}
						onRetry={() => void workers.reload()}
						onChanged={workersChanged}
						onAddWorkers={own && !archived ? () => (addWorkersOpen = true) : undefined}
					/>
				</section>

				<!-- The thread: reports and instructions -->
				<section class="flex flex-col gap-2">
					<div class="flex h-7 items-center gap-2">
						<MessageSquareText class="size-4 text-faint" />
						<h2 class="text-sm font-medium text-fg">Thread</h2>
						<span class="text-xs text-faint">reports and instructions</span>
					</div>
					<SupervisorThread
						supervisor={current}
						canPost={canInstruct}
						bind:textarea={threadInput}
					/>
				</section>

				<!-- The tunnels it connects on its machine (./centrum vpn up) -->
				<section class="flex flex-col gap-2">
					<div class="flex h-7 items-center gap-2">
						<GlobeLock class="size-4 text-faint" />
						<h2 class="text-sm font-medium text-fg">Tunnels</h2>
						<span class="text-xs text-faint">connected on its machine with ./centrum vpn up</span>
					</div>
					<div class="overflow-hidden rounded-lg border border-border">
						{#if tunnels.loading && !tunnels.data}
							<SkeletonList rows={1} />
						{:else if tunnels.error && !tunnels.data}
							<LoadError
								error={tunnels.error}
								what="tunnels"
								size="sm"
								onRetry={() => void tunnels.reload()}
							/>
						{:else if tunnels.data?.length === 0}
							<p class="flex min-h-9 items-center px-4 py-2 text-xs text-faint">
								None. Owners and admins assign a competition's tunnels in Settings → Integrations.
							</p>
						{:else if tunnels.data}
							<div class="divide-y divide-border">
								{#each tunnels.data as { tunnel, competition } (tunnel.id)}
									<a
										href="/settings/integrations?competition={competition.id}"
										class="flex h-9 items-center gap-2.5 px-4 text-sm focus-ring-inset hover:bg-surface-hover"
									>
										<span class="truncate font-medium text-fg">{tunnel.name}</span>
										<Badge variant="outline">{TUNNEL_KIND_LABEL[tunnel.kind]}</Badge>
										<span class="truncate text-xs text-faint">{competition.name}</span>
										<span class="flex-1"></span>
										<span class="hidden truncate font-mono text-xs text-muted sm:block">
											{tunnel.summary.endpoint}
										</span>
									</a>
								{/each}
							</div>
						{/if}
					</div>
				</section>
			{:else}
				<!-- Participations -->
				<section class="flex flex-col gap-2">
					<div class="flex h-7 items-center gap-2">
						<Flag class="size-4 text-faint" />
						<h2 class="text-sm font-medium text-fg">Challenges</h2>
						{#if participations.data}
							<span class="tabular text-xs text-faint">{currentParticipations.length} current</span>
						{/if}
					</div>
					<div class="overflow-hidden rounded-lg border border-border">
						{#if participations.loading && !participations.data}
							<SkeletonList rows={3} />
						{:else if participations.error && !participations.data}
							<LoadError
								error={participations.error}
								what="participations"
								size="sm"
								onRetry={() => void participations.reload()}
							/>
						{:else if orderedParticipations.length === 0}
							<EmptyState
								size="sm"
								icon={Flag}
								title="Not participating in any challenge"
								description={current.assignment
									? `It joins ${current.assignment.challenge_name} at its first check-in.`
									: 'Assign it to a challenge; it joins at its first check-in.'}
							/>
						{:else}
							<div class="divide-y divide-border">
								{#each orderedParticipations as p (p.participant.id)}
									{@const left = !!p.participant.left_at}
									<ListRow {...nav.rowProps(p)} href={participationHref(p)}>
										<ChallengeStatusIcon
											status={p.challenge.status}
											official={p.challenge.official_status}
											tooltip
										/>
										<span class="flex min-w-0 shrink-0 items-baseline gap-1.5">
											<span class="truncate font-medium {left ? 'text-muted' : 'text-fg'}">
												{p.challenge.name}
											</span>
											<span class="hidden truncate text-xs text-faint sm:inline">
												{p.competition.name}
											</span>
										</span>
										<span class="min-w-0 flex-1 truncate text-xs text-muted">
											{p.participant.objective ?? ''}
										</span>
										{#if left}
											<Badge>
												Left <RelativeTime date={p.participant.left_at} tooltip={false} />
											</Badge>
										{:else}
											<ReportedStatusBadge status={p.participant.status} />
										{/if}
										<span class="hidden w-28 justify-end text-xs text-faint md:flex">
											{#if left}
												{formatDuration(p.participant.joined_at, p.participant.left_at)} total
											{:else if p.participant.last_activity_at}
												<RelativeTime date={p.participant.last_activity_at} prefix="active" />
											{:else}
												<RelativeTime date={p.participant.joined_at} prefix="joined" />
											{/if}
										</span>
									</ListRow>
								{/each}
							</div>
						{/if}
					</div>
				</section>
			{/if}

			<!-- Tokens -->
			<section class="flex flex-col gap-2">
				<div class="flex h-7 items-center gap-2">
					<KeyRound class="size-4 text-faint" />
					<h2 class="text-sm font-medium text-fg">Tokens</h2>
					{#if tokens.data}
						<span class="tabular text-xs text-faint">{activeTokens.length} active</span>
					{/if}
					<span class="flex-1"></span>
					{#if own && !archived}
						<Button variant="ghost" size="xs" icon={Plus} onclick={() => (createTokenOpen = true)}>
							New token
						</Button>
					{/if}
				</div>
				<div class="overflow-hidden rounded-lg border border-border">
					{#if !manageable}
						<EmptyState
							size="sm"
							icon={KeyRound}
							title="Managed by {current.owner.display_name}"
							description="Only the agent's owner or an admin can see and manage its tokens."
						/>
					{:else if tokens.loading && !tokens.data}
						<SkeletonList rows={2} meta={false} />
					{:else if tokens.error && !tokens.data}
						<LoadError
							error={tokens.error}
							what="tokens"
							size="sm"
							onRetry={() => void tokens.reload()}
						/>
					{:else if (tokens.data ?? []).length === 0}
						<EmptyState
							size="sm"
							icon={KeyRound}
							title="No tokens"
							description={own
								? 'Create a token to connect the agent. You get the token and a personalised AGENTS.md once.'
								: `Only ${current.owner.display_name} can create tokens for this agent.`}
						>
							{#if !archived && own}
								<Button size="sm" icon={Plus} onclick={() => (createTokenOpen = true)}>
									Create token
								</Button>
							{/if}
						</EmptyState>
					{:else}
						<div class="divide-y divide-border">
							{#each activeTokens as token (token.id)}
								<TokenRow {token} canRevoke onRevoke={askRevoke} />
							{/each}
							{#if activeTokens.length === 0}
								<p class="flex h-row items-center px-4 text-xs text-faint">
									{archived
										? 'No active tokens. Archived agents cannot authenticate.'
										: 'No active tokens. The agent cannot authenticate until you create one.'}
								</p>
							{/if}
							{#if inactiveTokens.length}
								<button
									type="button"
									class="flex h-8 w-full items-center px-4 text-xs text-muted outline-none hover:bg-surface-hover hover:text-fg focus-visible:bg-surface-hover"
									onclick={() => (showInactive = !showInactive)}
								>
									{showInactive ? 'Hide' : 'Show'}
									{inactiveTokens.length} revoked or expired
									{inactiveTokens.length === 1 ? 'token' : 'tokens'}
								</button>
								{#if showInactive}
									{#each inactiveTokens as token (token.id)}
										<TokenRow {token} />
									{/each}
								{/if}
							{/if}
						</div>
					{/if}
				</div>
			</section>

			<!-- AGENTS.md (owner only) -->
			{#if !own}
				<section class="flex flex-col gap-2">
					<div class="flex h-7 items-center gap-2">
						<FileText class="size-4 text-faint" />
						<h2 class="text-sm font-medium text-fg">AGENTS.md</h2>
					</div>
					<p class="-mt-1 text-xs text-muted">
						Only {current.owner.display_name} can copy this agent's AGENTS.md.
					</p>
				</section>
			{:else}
				<section class="flex flex-col gap-2">
					<div class="flex h-7 items-center gap-2">
						<FileText class="size-4 text-faint" />
						<h2 class="text-sm font-medium text-fg">AGENTS.md</h2>
						{#if agentsMd.data && !withCredentials}
							<span class="text-xs text-faint">template</span>
						{/if}
					</div>
					{#if withCredentials}
						<p class="-mt-1 flex items-center gap-1.5 text-xs text-muted">
							<ShieldAlert class="size-3.5 shrink-0 text-warning" />
							{supervisor
								? "Contains this supervisor's token, which can get every worker's token. Keep it private, like a password."
								: "Contains this agent's token. Keep it private, like a password."}
						</p>
					{:else if agentsMd.data}
						<div
							class="-mt-1 flex items-center gap-3 rounded-md border border-border bg-bg-subtle py-1.5 pr-1.5 pl-3"
						>
							<p class="min-w-0 flex-1 text-xs text-muted">
								{#if archived}
									No credentials in this copy. Restore the agent to generate the full file.
								{:else}
									No credentials in this copy. Generate the full file, ready to paste.
								{/if}
							</p>
							{#if !archived}
								<Button
									size="sm"
									variant="primary"
									icon={FileText}
									loading={generating}
									tooltip="Creates a new token for this file. Older tokens stay active, so a running agent keeps working."
									onclick={generate}
								>
									Generate AGENTS.md
								</Button>
							{/if}
						</div>
					{/if}
					{#if agentsMd.loading && !agentsMd.data}
						<Skeleton class="h-48 w-full rounded-md" />
					{:else if agentsMd.error && !agentsMd.data}
						<div class="rounded-lg border border-border">
							<LoadError
								error={agentsMd.error}
								what="AGENTS.md"
								size="sm"
								onRetry={() => void agentsMd.reload()}
							/>
						</div>
					{:else if agentsMd.data}
						<DefaultPromptNote prompt={agentsMd.data.default_prompt} />
						<AgentsMdBlock content={agentsMd.data.content} filename={agentsMd.data.filename} />
					{/if}
				</section>
			{/if}

			<p class="text-2xs text-faint" title={formatAbsolute(current.created_at)}>
				Agent ID <span class="font-mono">{current.id}</span>
			</p>
		</div>
	{/if}
</Page>

<AgentFormDialog bind:open={editOpen} agent={current ?? null} onSaved={saved} />
<CreateTokenDialog bind:open={createTokenOpen} agent={current ?? null} onCreated={tokenCreated} />
<TokenCreatedDialog
	bind:open={tokenCreatedOpen}
	agentName={current?.name ?? ''}
	created={createdToken}
	onClose={() => (createdToken = null)}
/>
<RotateTokenDialog bind:open={rotateOpen} agent={current ?? null} onRotated={rotated} />
<ConfirmDialog
	bind:open={revokeOpen}
	title="Revoke token?"
	description={revokeTarget
		? `“${revokeTarget.name || revokeTarget.token_prefix}” (${revokeTarget.token_prefix}…) stops working immediately. Agents using it get 401 on their next request.`
		: undefined}
	confirmLabel="Revoke token"
	variant="danger"
	onConfirm={revoke}
/>
<ConfirmDialog
	bind:open={archiveOpen}
	title="Archive {current?.name ?? kindLabel}?"
	description={supervisor
		? 'Archiving revokes all of its tokens immediately. Its workers keep their tokens and assignments, but no one reports their health or reads your instructions. You can restore it later, but tokens stay revoked.'
		: 'Archiving revokes all of its tokens immediately and marks its active participations as left. Its messages and history stay in the challenges. You can restore it later, but tokens stay revoked.'}
	confirmLabel="Archive {kindLabel}"
	variant="danger"
	onConfirm={() => setArchived(true)}
/>
{#if current && supervisor}
	<AddWorkersDialog
		bind:open={addWorkersOpen}
		supervisor={current}
		workers={workers.data ?? []}
		onAdded={workersChanged}
	/>
{/if}
