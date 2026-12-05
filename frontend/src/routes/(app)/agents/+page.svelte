<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { untrack } from 'svelte';
	import {
		Archive,
		Bot,
		ChevronDown,
		Copy,
		Ellipsis,
		ExternalLink,
		FileText,
		Flag,
		Group,
		KeyRound,
		Network,
		Plus,
		RefreshCw,
		Search,
		SlidersHorizontal,
		Terminal,
		Trophy,
		Unlink,
		X
	} from '@lucide/svelte';
	import { api, realtime, unwrap } from '$lib/api';
	import FreshnessIndicator from '$lib/components/domain/FreshnessIndicator.svelte';
	import HealthBadge from '$lib/components/domain/HealthBadge.svelte';
	import Page from '$lib/components/shell/Page.svelte';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import Badge from '$lib/components/ui/Badge.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import Checkbox from '$lib/components/ui/Checkbox.svelte';
	import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu';
	import EmptyState from '$lib/components/ui/EmptyState.svelte';
	import GroupHeader from '$lib/components/ui/GroupHeader.svelte';
	import Kbd from '$lib/components/ui/Kbd.svelte';
	import List from '$lib/components/ui/List.svelte';
	import ListRow from '$lib/components/ui/ListRow.svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import SkeletonList from '$lib/components/ui/SkeletonList.svelte';
	import Tooltip from '$lib/components/ui/Tooltip.svelte';
	import { toast } from '$lib/components/ui/toast';
	import AssignChallengeDialog from '$lib/features/assignments/AssignChallengeDialog.svelte';
	import { unassignAgent } from '$lib/features/assignments/assignment';
	import LoadError from '$lib/features/common/LoadError.svelte';
	import AgentListToolbar from '$lib/features/agents/AgentListToolbar.svelte';
	import {
		AgentListDisplay,
		buildAgentList,
		filterOptions,
		GROUPING_LABEL,
		GROUPINGS,
		ORDERING_LABEL,
		ORDERINGS,
		type AgentStatus
	} from '$lib/features/agents/agent-list';
	import { ChallengeChoices } from '$lib/features/agents/challenge-choices.svelte';
	import CreateAgentsDialog from '$lib/features/agents/CreateAgentsDialog.svelte';
	import CreateSupervisorDialog from '$lib/features/agents/CreateSupervisorDialog.svelte';
	import GenerateAgentsMdDialog from '$lib/features/agents/GenerateAgentsMdDialog.svelte';
	import { copyFullAgentsMd } from '$lib/features/agents/bulk';
	import RotateTokenDialog from '$lib/features/agents/RotateTokenDialog.svelte';
	import {
		canManageAgent,
		harnessModel,
		isOwnAgent,
		type Agent
	} from '$lib/features/agents/agents';
	import {
		isSupervisor,
		isUnsupervised,
		type SupervisorMessage
	} from '$lib/features/agents/supervisors';
	import { useCommands } from '$lib/keyboard/commands.svelte';
	import { useListNavigation } from '$lib/keyboard/list-navigation.svelte';
	import { useShortcut } from '$lib/keyboard/shortcuts.svelte';
	import { app } from '$lib/stores/app.svelte';
	import { Persisted } from '$lib/stores/persisted.svelte';
	import { cn, debounce, userAvatarUrl } from '$lib/utils';
	import { Resource } from '$lib/utils/resource.svelte';

	const showArchived = new Persisted<boolean>(
		'centrum:agents-show-archived',
		false,
		(v): v is boolean => typeof v === 'boolean'
	);
	// Group, sort, filters and collapsed groups (persisted).
	const display = new AgentListDisplay();
	let displayOpen = $state(false);

	let query = $state('');
	let createOpen = $state(false);
	let createSupervisorOpen = $state(false);
	let archiveOpen = $state(false);

	const agents = new Resource(async () => {
		const teamId = app.teamId;
		if (!teamId) return [] as Agent[];
		const list = await unwrap(
			api.GET('/agents', { params: { query: { include_archived: showArchived.current } } })
		);
		return list.items;
	});

	$effect(() => {
		void app.teamId;
		void showArchived.current;
		untrack(() => void agents.reload({ silent: !!agents.data }));
	});

	// Assignments change from other tabs, the challenge page and agents themselves.
	const refresh = debounce(() => void agents.reload({ silent: true }), 400);

	/**
	 * `agent.updated` (health, rename, archive, new workers): replace a listed agent in place;
	 * anything that changes the set of agents or a supervisor's worker count reloads.
	 */
	function agentUpdated(next: Agent) {
		const list = agents.data;
		const current = list?.find((a) => a.id === next.id);
		if (!list || !current || !!current.archived_at !== !!next.archived_at) {
			refresh();
			return;
		}
		agents.set(list.map((a) => (a.id === next.id ? next : a)));
	}

	/** A supervisor's report moves its "last report" time. */
	function supervisorMessage(message: SupervisorMessage) {
		const list = agents.data;
		if (!list || message.sender_kind !== 'supervisor') return;
		agents.set(
			list.map((a) =>
				a.id === message.supervisor_id && a.fleet
					? { ...a, fleet: { ...a.fleet, last_report_at: message.created_at } }
					: a
			)
		);
	}

	$effect(() => {
		const offs = [
			realtime.on('agent.assigned', () => refresh()),
			realtime.on('agent.updated', (e) => agentUpdated(e.data.agent)),
			realtime.on('supervisor.message.created', (e) => supervisorMessage(e.data.message)),
			realtime.onReconnect(() => refresh())
		];
		return () => {
			offs.forEach((off) => off());
			refresh.cancel();
		};
	});

	let assignOpen = $state(false);
	let assignTarget = $state<Agent | null>(null);
	function openAssign(agent: Agent) {
		assignTarget = agent;
		assignOpen = true;
	}
	async function unassign(agent: Agent) {
		if (await unassignAgent(agent)) refresh();
	}

	// "Copy AGENTS.md": the full file with the token (a new token when none is stored).
	async function copyAgentsMd(agent: Agent) {
		const result = await copyFullAgentsMd(agent);
		if (result?.generated) refresh();
	}

	// "Rotate token": confirm, revoke and re-create, then the one-time AGENTS.md dialog.
	let rotateOpen = $state(false);
	let rotateTarget = $state<Agent | null>(null);
	function openRotate(agent: Agent) {
		rotateTarget = agent;
		rotateOpen = true;
	}

	// `?new=1` (palette "Create agent", other pages) opens the dialog once; `?new=supervisor`
	// (palette "Create supervisor") the supervisor's.
	$effect(() => {
		const which = page.url.searchParams.get('new');
		if (which !== '1' && which !== 'supervisor') return;
		// Open after the URL is cleaned up, so the navigation cannot race the dialog.
		void goto('/agents', { replaceState: true, keepFocus: true, noScroll: true }).then(() => {
			if (which === 'supervisor') createSupervisorOpen = true;
			else createOpen = true;
		});
	});

	const me = $derived(app.user?.id);

	function ownerLabel(agent: Agent): string {
		return agent.owner.id === me ? 'You' : agent.owner.display_name;
	}

	/** Current competition first, then the others newest first, unknown (archived) ones last. */
	function competitionRank(id: string): number {
		if (id === app.competition?.id) return -1;
		const index = app.competitions.findIndex((c) => c.id === id);
		return index === -1 ? app.competitions.length : index;
	}

	const all = $derived(agents.data ?? []);
	// Supervisors have their own section above the list; the list, its filters and its
	// groups are the other agents.
	const supervisors = $derived(all.filter(isSupervisor));
	const workers = $derived(all.filter((a) => !isSupervisor(a)));
	const supervisorsById = $derived(new Map(supervisors.map((s) => [s.id, s])));
	const list = $derived(
		buildAgentList(workers, {
			query,
			filters: display.filters,
			grouping: display.grouping,
			ordering: display.ordering,
			searchText: (a) => ownerLabel(a),
			competitionRank,
			ownerId: display.owner === 'mine' ? (me ?? null) : null,
			supervisors: supervisorsById
		})
	);
	/** Supervisors in the Mine/Everyone scope that match the search, by name. */
	const shownSupervisors = $derived.by(() => {
		const q = query.trim().toLowerCase();
		const mine = display.owner === 'mine';
		return supervisors
			.filter((s) => !mine || s.owner.id === me)
			.filter(
				(s) =>
					!q ||
					[s.name, s.owner.display_name, s.harness ?? '', s.model ?? '', ownerLabel(s)]
						.join(' ')
						.toLowerCase()
						.includes(q)
			)
			.sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }));
	});
	const supervisorsCollapsed = $derived(display.isCollapsed('supervisors'));
	/** Others' agents hidden by "Mine" (offered in the empty state). */
	const othersHidden = $derived(display.owner === 'mine' && all.some((a) => a.owner.id !== me));
	const groups = $derived(list.groups);
	const options = $derived(filterOptions(workers, competitionRank, supervisorsById));
	const filtersActive = $derived(display.filterCount > 0 || query.trim() !== '');
	const emptyDescription = $derived.by(() => {
		const q = query.trim();
		const mine = display.owner === 'mine';
		if (q)
			return `Nothing matches “${q}”${filtersActive || mine ? ' with the current filters' : ''}.`;
		if (display.filterCount) return 'No agents match the current filters.';
		return mine ? 'You do not own any agents yet.' : 'No agents to show.';
	});

	/** Group headers over the list: always when grouped, and under the supervisors' section. */
	const headed = $derived(display.grouping !== 'none' || shownSupervisors.length > 0);

	/** Rows in display order, without collapsed groups: keyboard navigation and selection. */
	const rows = $derived([
		...(supervisorsCollapsed ? [] : shownSupervisors),
		...groups.flatMap((g) => (headed && display.isCollapsed(g.key) ? [] : g.agents))
	]);

	// Challenge points for the challenge headers: the current competition's come with the
	// app, other competitions' are fetched once when an agent is assigned there.
	const challengeChoices = new ChallengeChoices();
	$effect(() => {
		if (display.grouping !== 'challenge') return;
		const current = app.competition?.id;
		if (all.some((a) => a.assignment && a.assignment.competition_id !== current))
			untrack(() => void challengeChoices.loadOthers());
	});
	const pointsOf = (challengeId: string) => challengeChoices.find(challengeId)?.points;

	const nav = useListNavigation<Agent>({
		items: () => rows,
		getId: (a) => a.id,
		onOpen: (a) => goto(`/agents/${a.id}`),
		group: 'Agents'
	});

	function clearAll() {
		display.clearFilters();
		query = '';
	}

	// Selected agents the current user may archive (owner or admin), not archived yet.
	const archivable = $derived(nav.selectedItems.filter((a) => !a.archived_at && canManageAgent(a)));
	const notArchivable = $derived(nav.selected.size - archivable.length);

	// "Generate AGENTS.md" for the selected agents the user owns (not archived); only the owner
	// may get an agent's AGENTS.md. Which ones already have credentials is checked when it runs,
	// not on list load. The dialog lists the others as skipped.
	const generatable = $derived(nav.selectedItems.filter((a) => !a.archived_at && isOwnAgent(a)));
	let generateOpen = $state(false);
	let generateTargets = $state.raw<Agent[]>([]);
	function openGenerate() {
		generateTargets = nav.selectedItems;
		generateOpen = true;
	}

	// Drop selections that are no longer listed (filter, archived hidden, reload).
	$effect(() => {
		const ids = rows.map((a) => a.id);
		untrack(() => {
			for (const id of nav.selected) if (!ids.includes(id)) nav.selected.delete(id);
		});
	});

	useShortcut({
		id: 'agents:create',
		keys: 'c',
		description: 'Create agents',
		group: 'Agents',
		handler: () => {
			createOpen = true;
		}
	});
	useShortcut({
		id: 'agents:create-supervisor',
		keys: 'shift+c',
		description: 'Create a supervisor',
		group: 'Agents',
		handler: () => {
			createSupervisorOpen = true;
		}
	});
	useShortcut({
		id: 'agents:display',
		keys: 'v',
		description: 'Display options',
		group: 'Agents',
		handler: () => {
			displayOpen = !displayOpen;
		}
	});
	useShortcut({
		id: 'agents:select-all',
		keys: 'mod+a',
		description: 'Select all listed agents',
		group: 'Agents',
		when: () => rows.length > 0,
		handler: () => nav.selectAll()
	});

	const focused = $derived(rows.find((a) => a.id === nav.focusedId) ?? null);

	useCommands(() => [
		{
			id: 'agents.assign-focused',
			label: focused?.assignment
				? `Reassign ${focused.name}…`
				: `Assign ${focused?.name ?? 'agent'} to a challenge…`,
			group: 'Agents',
			icon: Flag,
			keywords: ['assign', 'reassign', 'challenge'],
			priority: 9,
			when: () => !!focused && !focused.archived_at && !isSupervisor(focused),
			run: () => focused && openAssign(focused)
		},
		{
			id: 'agents.copy-agents-md-focused',
			label: `Copy AGENTS.md of ${focused?.name ?? 'agent'}`,
			group: 'Agents',
			icon: Copy,
			keywords: ['agents.md', 'token', 'credentials', 'paste'],
			priority: 8,
			when: () => !!focused && !focused.archived_at && isOwnAgent(focused),
			run: () => focused && void copyAgentsMd(focused)
		},
		{
			id: 'agents.rotate-focused',
			label: `Rotate token of ${focused?.name ?? 'agent'}…`,
			group: 'Agents',
			icon: RefreshCw,
			keywords: ['token', 'rotate', 'agents.md', 'credentials'],
			priority: 8,
			when: () => !!focused && !focused.archived_at && isOwnAgent(focused),
			run: () => focused && openRotate(focused)
		},
		{
			id: 'agents.unassign-focused',
			label: `Unassign ${focused?.name ?? 'agent'}`,
			group: 'Agents',
			icon: Unlink,
			priority: 8,
			when: () => !!focused?.assignment,
			run: () => focused && void unassign(focused)
		},
		{
			id: 'agents.group',
			label: 'Group agents by…',
			group: 'Agents',
			icon: Group,
			hint: GROUPING_LABEL[display.grouping],
			placeholder: 'Group agents by…',
			priority: 7,
			children: () =>
				GROUPINGS.map((g) => ({
					id: `agents.group.${g}`,
					label: GROUPING_LABEL[g],
					hint: display.grouping === g ? 'Current' : undefined,
					run: () => (display.grouping = g)
				}))
		},
		{
			id: 'agents.sort',
			label: 'Sort agents by…',
			group: 'Agents',
			icon: SlidersHorizontal,
			hint: ORDERING_LABEL[display.ordering],
			placeholder: 'Sort agents by…',
			priority: 7,
			children: () =>
				ORDERINGS.map((o) => ({
					id: `agents.sort.${o}`,
					label: ORDERING_LABEL[o],
					hint: display.ordering === o ? 'Current' : undefined,
					run: () => (display.ordering = o)
				}))
		},
		...(display.filterCount > 0
			? [
					{
						id: 'agents.filter.clear',
						label: 'Clear agent filters',
						group: 'Agents',
						icon: X,
						priority: 7,
						run: () => display.clearFilters()
					}
				]
			: []),
		{
			id: 'agents.generate-agents-md',
			label: `Generate AGENTS.md for ${generatable.length} selected ${generatable.length === 1 ? 'agent' : 'agents'}`,
			group: 'Agents',
			icon: FileText,
			keywords: ['agents.md', 'token', 'credentials', 'paste', 'bulk', 'zip'],
			priority: 9,
			when: () => generatable.length > 0,
			run: openGenerate
		},
		{
			id: 'agents.archive-selected',
			label: `Archive ${archivable.length} selected ${archivable.length === 1 ? 'agent' : 'agents'}…`,
			group: 'Agents',
			icon: Archive,
			keywords: ['archive', 'revoke', 'bulk', 'selected'],
			when: () => archivable.length > 0,
			run: () => (archiveOpen = true)
		}
	]);

	async function archiveSelected() {
		const targets = archivable;
		let ok = 0;
		const failures: string[] = [];
		for (const agent of targets) {
			try {
				await unwrap(
					api.PATCH('/agents/{agentId}', {
						params: { path: { agentId: agent.id } },
						body: { archived: true }
					})
				);
				ok++;
			} catch (e) {
				failures.push(`${agent.name}: ${e instanceof Error ? e.message : 'failed'}`);
			}
		}
		nav.selected.clear();
		void agents.reload({ silent: true });
		if (ok) toast.success(`Archived ${ok} ${ok === 1 ? 'agent' : 'agents'}`);
		if (failures.length) {
			toast.error(`Could not archive ${failures.length}`, { description: failures.join('\n') });
		}
	}

	function agentsCreated() {
		void agents.reload({ silent: true });
	}

	function stop(event: MouseEvent) {
		event.preventDefault();
		event.stopPropagation();
	}

	/** A plain click opens the row (it is a link); modifier clicks select. */
	function rowClick(agent: Agent, event: MouseEvent) {
		if (event.metaKey || event.ctrlKey || event.shiftKey) {
			event.preventDefault();
			if (event.shiftKey) nav.selectRange(agent.id);
			else nav.toggleSelected(agent.id);
		}
	}
</script>

<Page breadcrumbs={[{ label: 'Agents', icon: Bot }]}>
	{#snippet actions()}
		<Button
			size="sm"
			icon={Network}
			tooltip="Create a supervisor that launches and watches workers on your machine"
			shortcut="shift+c"
			onclick={() => (createSupervisorOpen = true)}
		>
			New supervisor
		</Button>
		<Button
			variant="primary"
			size="sm"
			icon={Plus}
			tooltip="Create one or many agents"
			shortcut="c"
			onclick={() => (createOpen = true)}
		>
			New agents
		</Button>
	{/snippet}
	{#snippet toolbar()}
		<AgentListToolbar
			{display}
			{options}
			showArchived={showArchived.current}
			onShowArchivedChange={(v) => (showArchived.current = v)}
			bind:query
			bind:displayOpen
			shown={list.shown + shownSupervisors.length}
			total={all.length}
		/>
	{/snippet}

	{#if agents.loading && !agents.data}
		<SkeletonList rows={8} />
	{:else if agents.error && !agents.data}
		<LoadError error={agents.error} what="agents" onRetry={() => void agents.reload()} />
	{:else if (agents.data ?? []).length === 0}
		<EmptyState
			icon={Bot}
			title="No agents yet"
			description="Create one identity per independently running agent — one at a time or up to 50 at once. Each gets its own revocable token and a personalised AGENTS.md. Centrum never runs agents itself; a supervisor that you run can launch them for you."
		>
			<div class="flex items-center gap-2">
				<Button size="sm" icon={Network} onclick={() => (createSupervisorOpen = true)}>
					New supervisor
				</Button>
				<Button variant="primary" size="sm" icon={Plus} onclick={() => (createOpen = true)}>
					Create agents
				</Button>
			</div>
		</EmptyState>
	{:else if list.shown === 0 && shownSupervisors.length === 0}
		<EmptyState icon={Search} size="sm" title="No matching agents" description={emptyDescription}>
			{#if othersHidden}
				<Button size="sm" onclick={() => (display.owner = 'everyone')}>
					Show everyone's agents
				</Button>
			{/if}
			{#if filtersActive}
				<Button size="sm" icon={X} onclick={clearAll}>Clear filters</Button>
			{/if}
		</EmptyState>
	{:else}
		<List label="Agents" class="pb-16">
			{#if shownSupervisors.length}
				<GroupHeader
					label="Supervisors"
					count={shownSupervisors.length}
					open={!supervisorsCollapsed}
					onOpenChange={(open) => display.setCollapsed('supervisors', !open)}
					controls="agents-supervisors"
				>
					{#snippet icon()}<Network class="size-3.5 text-faint" />{/snippet}
					{#snippet meta()}
						<span class="truncate">Launch and watch workers on their owner's machine</span>
					{/snippet}
				</GroupHeader>
				{#if !supervisorsCollapsed}
					<div id="agents-supervisors">
						{#each shownSupervisors as supervisor (supervisor.id)}
							{@render supervisorRow(supervisor)}
						{/each}
					</div>
				{/if}
			{/if}
			{#if list.shown === 0 && filtersActive}
				<EmptyState
					icon={Search}
					size="sm"
					title="No matching agents"
					description={emptyDescription}
				>
					{#if filtersActive}
						<Button size="sm" icon={X} onclick={clearAll}>Clear filters</Button>
					{/if}
				</EmptyState>
			{/if}
			{#each groups as group (group.key)}
				{@const grouped = headed}
				{@const collapsed = grouped && display.isCollapsed(group.key)}
				{#if grouped}
					{@const points = group.challengeId ? pointsOf(group.challengeId) : undefined}
					<GroupHeader
						label={group.label}
						count={group.agents.length}
						open={!collapsed}
						onOpenChange={(open) => display.setCollapsed(group.key, !open)}
						controls="agents-group-{group.key}"
						href={group.challengeId
							? `/challenges/${group.challengeId}`
							: group.supervisorId && !group.archived
								? `/agents/${group.supervisorId}`
								: undefined}
					>
						{#snippet icon()}
							{@render groupIcon(group.status, group.none)}
						{/snippet}
						{#snippet meta()}
							{#if group.competitionName}
								<span class="truncate">{group.competitionName}</span>
							{/if}
							{#if points !== undefined}
								<span aria-hidden="true">·</span>
								<span class="shrink-0 tabular">{points} pts</span>
							{/if}
							{#if group.supervisorId && group.archived}
								<span>archived · its workers are unsupervised</span>
							{/if}
						{/snippet}
					</GroupHeader>
				{/if}
				{#if !collapsed}
					<div id="agents-group-{group.key}">
						{#each group.agents as agent (agent.id)}
							{@render row(agent)}
						{/each}
					</div>
				{/if}
			{/each}
		</List>
	{/if}
</Page>

{#snippet groupIcon(status: AgentStatus | undefined, none: boolean | undefined)}
	{#if status === 'archived'}
		<Archive class="size-3.5 text-faint" />
	{:else if status}
		<span
			aria-hidden="true"
			class={cn(
				'inline-block size-2 shrink-0 rounded-full',
				status === 'recent' && 'bg-freshness-recent',
				status === 'stale' && 'bg-freshness-stale',
				status === 'unknown' && 'border-[1.5px] border-freshness-unknown'
			)}
		></span>
	{:else if none}
		<Unlink class="size-3.5 text-faint" />
	{:else if display.grouping === 'challenge'}
		<Flag class="size-3.5 text-faint" />
	{:else if display.grouping === 'competition'}
		<Trophy class="size-3.5 text-faint" />
	{:else if display.grouping === 'harness'}
		<Terminal class="size-3.5 text-faint" />
	{:else if display.grouping === 'supervisor'}
		<Network class="size-3.5 text-faint" />
	{/if}
{/snippet}

<!-- The row's checkbox: plain clicks must not navigate the row link. -->
{#snippet selectBox(agent: Agent)}
	{@const selected = nav.isSelected(agent.id)}
	<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
	<span
		class={cn(
			'-ml-1 flex w-4 shrink-0 justify-center opacity-0 group-hover/row:opacity-100 group-data-focused/row:opacity-100',
			(selected || nav.selected.size > 0) && 'opacity-100'
		)}
		onclick={stop}
	>
		<Checkbox
			checked={selected}
			onCheckedChange={() => nav.toggleSelected(agent.id)}
			aria-label="Select {agent.name}"
			tabindex={-1}
		/>
	</span>
{/snippet}

{#snippet supervisorRow(supervisor: Agent)}
	{@const fleet = supervisor.fleet}
	<ListRow
		{...nav.rowProps(supervisor)}
		href="/agents/{supervisor.id}"
		density="compact"
		class="gap-2.5"
		onclick={(event: MouseEvent) => rowClick(supervisor, event)}
	>
		{@render selectBox(supervisor)}
		<Avatar
			name={supervisor.name}
			kind="agent"
			colorKey={supervisor.id}
			size="xs"
			class={supervisor.archived_at ? 'opacity-50' : ''}
		/>
		<span
			class={cn(
				'min-w-0 shrink truncate font-medium',
				supervisor.archived_at ? 'text-muted' : 'text-fg'
			)}
		>
			{supervisor.name}
		</span>
		{#if supervisor.archived_at}
			<Badge icon={Archive}>Archived</Badge>
		{/if}
		{#if harnessModel(supervisor)}
			<span class="hidden min-w-0 truncate text-xs text-faint sm:block">
				{harnessModel(supervisor)}
			</span>
		{/if}
		<span class="flex-1"></span>
		<span class="hidden w-36 min-w-0 items-center gap-1.5 text-xs text-muted md:flex">
			<Avatar
				name={supervisor.owner.display_name}
				src={userAvatarUrl(supervisor.owner)}
				colorKey={supervisor.owner.id}
				size="xs"
			/>
			<span class="truncate">{ownerLabel(supervisor)}</span>
		</span>
		<span class="hidden w-52 min-w-0 items-center gap-1.5 px-1.5 text-xs text-muted md:flex">
			<Bot class="size-3.5 shrink-0 text-faint" />
			<span class="shrink-0 tabular">
				{fleet?.worker_count ?? 0}
				{fleet?.worker_count === 1 ? 'worker' : 'workers'}
			</span>
			<span class="text-faint" aria-hidden="true">·</span>
			{#if fleet?.last_report_at}
				<RelativeTime date={fleet.last_report_at} prefix="reported" class="truncate text-faint" />
			{:else}
				<span class="truncate text-faint">no reports yet</span>
			{/if}
		</span>
		<Tooltip content="{supervisor.active_token_count} active tokens">
			{#snippet trigger({ props })}
				<span
					{...props}
					class={cn(
						'hidden w-9 items-center gap-1 tabular text-xs md:flex',
						supervisor.active_token_count ? 'text-muted' : 'text-faint'
					)}
				>
					<KeyRound class="size-3.5" />{supervisor.active_token_count}
				</span>
			{/snippet}
		</Tooltip>
		<span class="flex w-28 justify-end">
			<FreshnessIndicator freshness={supervisor.freshness} lastSeenAt={supervisor.last_seen_at} />
		</span>
		<!-- Row menu (must not navigate the row). -->
		<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
		<span class="-mr-1 flex w-7 justify-end" onclick={stop}>
			<DropdownMenu.Root>
				<DropdownMenu.Trigger>
					{#snippet child({ props })}
						<Button
							{...props}
							variant="ghost"
							size="xs"
							icon={Ellipsis}
							tabindex={-1}
							aria-label="Actions for {supervisor.name}"
							class="opacity-0 group-hover/row:opacity-100 group-data-focused/row:opacity-100 data-[state=open]:opacity-100"
						/>
					{/snippet}
				</DropdownMenu.Trigger>
				<DropdownMenu.Content align="end" class="min-w-52">
					<DropdownMenu.Item icon={ExternalLink} onSelect={() => goto(`/agents/${supervisor.id}`)}>
						Open
					</DropdownMenu.Item>
					{#if !supervisor.archived_at}
						{#if (fleet?.worker_count ?? 0) > 0}
							<DropdownMenu.Item
								icon={Bot}
								onSelect={() => display.setFilters({ supervisors: [supervisor.id] })}
							>
								Show its workers
							</DropdownMenu.Item>
						{/if}
						<DropdownMenu.Separator />
						{#if isOwnAgent(supervisor)}
							<DropdownMenu.Item icon={Copy} onSelect={() => void copyAgentsMd(supervisor)}>
								Copy AGENTS.md
							</DropdownMenu.Item>
							<DropdownMenu.Item icon={RefreshCw} onSelect={() => openRotate(supervisor)}>
								Rotate token
							</DropdownMenu.Item>
						{:else}
							<p class="max-w-56 px-2 py-1.5 text-xs text-faint">
								Only {supervisor.owner.display_name} can copy this supervisor's AGENTS.md.
							</p>
						{/if}
					{/if}
				</DropdownMenu.Content>
			</DropdownMenu.Root>
		</span>
	</ListRow>
{/snippet}

{#snippet row(agent: Agent)}
	<ListRow
		{...nav.rowProps(agent)}
		href="/agents/{agent.id}"
		density="compact"
		class="gap-2.5"
		onclick={(event: MouseEvent) => rowClick(agent, event)}
	>
		{@render selectBox(agent)}
		<Avatar
			name={agent.name}
			kind="agent"
			colorKey={agent.id}
			size="xs"
			class={agent.archived_at ? 'opacity-50' : ''}
		/>
		<span
			class={cn(
				'min-w-0 shrink truncate font-medium',
				agent.archived_at ? 'text-muted' : 'text-fg'
			)}
		>
			{agent.name}
		</span>
		{#if agent.archived_at}
			<Badge icon={Archive}>Archived</Badge>
		{:else if agent.supervisor_id}
			<HealthBadge
				health={agent.health}
				unsupervised={isUnsupervised(agent, supervisorsById)}
				supervisorName={supervisorsById.get(agent.supervisor_id)?.name}
			/>
		{/if}
		{#if harnessModel(agent)}
			<span class="hidden min-w-0 truncate text-xs text-faint sm:block">
				{harnessModel(agent)}
			</span>
		{/if}
		<span class="flex-1"></span>
		<span class="hidden w-36 min-w-0 items-center gap-1.5 text-xs text-muted md:flex">
			<Avatar
				name={agent.owner.display_name}
				src={userAvatarUrl(agent.owner)}
				colorKey={agent.owner.id}
				size="xs"
			/>
			<span class="truncate">{ownerLabel(agent)}</span>
		</span>
		<!-- Assignment: a menu to open, reassign or unassign (it must not navigate the row). -->
		<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
		<span class="hidden w-52 min-w-0 md:flex" onclick={stop}>
			{#if agent.archived_at}
				<span class="text-xs text-faint">—</span>
			{:else}
				<DropdownMenu.Root>
					<DropdownMenu.Trigger>
						{#snippet child({ props })}
							<button
								{...props}
								type="button"
								tabindex={-1}
								class={cn(
									'flex h-6 max-w-full min-w-0 items-center gap-1.5 rounded-md px-1.5 text-xs hover:bg-surface-active',
									agent.assignment ? 'text-muted hover:text-fg' : 'text-faint hover:text-muted'
								)}
								title={agent.assignment
									? `Assigned to ${agent.assignment.challenge_name} (${agent.assignment.competition_name})`
									: 'Not assigned to a challenge'}
							>
								<Flag class="size-3.5 shrink-0" />
								<span class="truncate">
									{agent.assignment ? agent.assignment.challenge_name : 'Unassigned'}
								</span>
								<ChevronDown class="size-3 shrink-0 opacity-60" />
							</button>
						{/snippet}
					</DropdownMenu.Trigger>
					<DropdownMenu.Content align="start" class="min-w-52">
						{#if agent.assignment}
							{@const assignment = agent.assignment}
							<DropdownMenu.Item
								icon={ExternalLink}
								onSelect={() => goto(`/challenges/${assignment.challenge_id}`)}
							>
								Open {assignment.challenge_name}
							</DropdownMenu.Item>
							<DropdownMenu.Item icon={Flag} onSelect={() => openAssign(agent)}>
								Reassign…
							</DropdownMenu.Item>
							<DropdownMenu.Separator />
							<DropdownMenu.Item icon={Unlink} onSelect={() => void unassign(agent)}>
								Unassign
							</DropdownMenu.Item>
						{:else}
							<DropdownMenu.Item icon={Flag} onSelect={() => openAssign(agent)}>
								Assign to a challenge…
							</DropdownMenu.Item>
						{/if}
					</DropdownMenu.Content>
				</DropdownMenu.Root>
			{/if}
		</span>
		<Tooltip content="{agent.active_token_count} active tokens">
			{#snippet trigger({ props })}
				<span
					{...props}
					class={cn(
						'hidden w-9 items-center gap-1 tabular text-xs md:flex',
						agent.active_token_count ? 'text-muted' : 'text-faint'
					)}
				>
					<KeyRound class="size-3.5" />{agent.active_token_count}
				</span>
			{/snippet}
		</Tooltip>
		<span class="flex w-28 justify-end">
			<FreshnessIndicator freshness={agent.freshness} lastSeenAt={agent.last_seen_at} />
		</span>
		<!-- Row menu (must not navigate the row). -->
		<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
		<span class="-mr-1 flex w-7 justify-end" onclick={stop}>
			<DropdownMenu.Root>
				<DropdownMenu.Trigger>
					{#snippet child({ props })}
						<Button
							{...props}
							variant="ghost"
							size="xs"
							icon={Ellipsis}
							tabindex={-1}
							aria-label="Actions for {agent.name}"
							class="opacity-0 group-hover/row:opacity-100 group-data-focused/row:opacity-100 data-[state=open]:opacity-100"
						/>
					{/snippet}
				</DropdownMenu.Trigger>
				<DropdownMenu.Content align="end" class="min-w-52">
					<DropdownMenu.Item icon={ExternalLink} onSelect={() => goto(`/agents/${agent.id}`)}>
						Open
					</DropdownMenu.Item>
					{#if !agent.archived_at}
						<DropdownMenu.Item icon={Flag} onSelect={() => openAssign(agent)}>
							{agent.assignment ? 'Reassign…' : 'Assign to a challenge…'}
						</DropdownMenu.Item>
						{#if agent.assignment}
							<DropdownMenu.Item icon={Unlink} onSelect={() => void unassign(agent)}>
								Unassign
							</DropdownMenu.Item>
						{/if}
						<DropdownMenu.Separator />
						{#if isOwnAgent(agent)}
							<DropdownMenu.Item icon={Copy} onSelect={() => void copyAgentsMd(agent)}>
								Copy AGENTS.md
							</DropdownMenu.Item>
							<DropdownMenu.Item icon={RefreshCw} onSelect={() => openRotate(agent)}>
								Rotate token
							</DropdownMenu.Item>
						{:else}
							<p class="max-w-56 px-2 py-1.5 text-xs text-faint">
								Only {agent.owner.display_name} can copy this agent's AGENTS.md.
							</p>
						{/if}
					{/if}
				</DropdownMenu.Content>
			</DropdownMenu.Root>
		</span>
	</ListRow>
{/snippet}

{#if nav.selected.size > 0}
	<div
		class="pointer-events-none fixed inset-x-0 bottom-6 z-40 flex justify-center"
		role="toolbar"
		aria-label="Selection actions"
	>
		<div
			class="pointer-events-auto flex h-10 animate-pop-in items-center gap-1 rounded-lg border border-border bg-surface pr-1.5 pl-3 shadow-popover"
		>
			<span class="mr-2 tabular text-xs text-fg">{nav.selected.size} selected</span>
			<Button
				variant="ghost"
				size="sm"
				onclick={() => nav.selectAll()}
				disabled={nav.selected.size === rows.length}
			>
				Select all {rows.length}
			</Button>
			<Button
				variant="ghost"
				size="sm"
				icon={FileText}
				disabled={generatable.length === 0}
				tooltip={generatable.length === 0
					? 'Only an agent’s owner can get its AGENTS.md, and none of the selected agents are yours'
					: generatable.length < nav.selected.size
						? `For the ${generatable.length} selected agents you own; the others are skipped. Agents without a stored AGENTS.md get a new token; old tokens stay active.`
						: 'Copy or download a full AGENTS.md (with its token) for each selected agent. Agents without one get a new token; old tokens stay active.'}
				onclick={openGenerate}
			>
				Generate AGENTS.md
			</Button>
			<Button
				variant="ghost"
				size="sm"
				icon={Archive}
				disabled={archivable.length === 0}
				tooltip={archivable.length === 0
					? 'None of the selected agents can be archived by you'
					: undefined}
				onclick={() => (archiveOpen = true)}
			>
				Archive…
			</Button>
			<span class="mx-1 h-4 w-px bg-border"></span>
			<Button variant="ghost" size="sm" onclick={() => nav.selected.clear()}>
				Clear <Kbd keys="esc" variant="subtle" class="ml-1" />
			</Button>
		</div>
	</div>
{/if}

<ConfirmDialog
	bind:open={archiveOpen}
	title="Archive {archivable.length} {archivable.length === 1 ? 'agent' : 'agents'}?"
	description="Archiving revokes all of their tokens immediately and marks their active participations as left. Messages and history stay in the challenges. Restoring is possible later, but tokens stay revoked."
	confirmLabel="Archive {archivable.length}"
	variant="danger"
	onConfirm={archiveSelected}
>
	<div class="flex flex-col gap-2 text-xs">
		<p class="flex flex-wrap gap-1">
			{#each archivable.slice(0, 12) as agent (agent.id)}
				<span
					class="inline-flex h-5 items-center rounded-sm bg-surface-active px-1.5 font-mono text-2xs whitespace-nowrap text-fg"
				>
					{agent.name}
				</span>
			{/each}
			{#if archivable.length > 12}
				<span class="inline-flex h-5 items-center text-muted">
					and {archivable.length - 12} more
				</span>
			{/if}
		</p>
		{#if notArchivable > 0}
			<p class="text-muted">
				{notArchivable} selected {notArchivable === 1 ? 'agent is' : 'agents are'} skipped (already archived,
				or owned by someone else and you are not an admin).
			</p>
		{/if}
	</div>
</ConfirmDialog>

<AssignChallengeDialog bind:open={assignOpen} agent={assignTarget} onAssigned={() => refresh()} />

<RotateTokenDialog bind:open={rotateOpen} agent={rotateTarget} onRotated={() => refresh()} />

<CreateAgentsDialog bind:open={createOpen} onCreated={agentsCreated} />

<CreateSupervisorDialog bind:open={createSupervisorOpen} onCreated={agentsCreated} />

<GenerateAgentsMdDialog
	bind:open={generateOpen}
	agents={generateTargets}
	onDone={() => void agents.reload({ silent: true })}
/>
