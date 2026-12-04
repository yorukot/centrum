<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { untrack } from 'svelte';
	import {
		Bot,
		CircleCheck,
		Flag,
		GitMerge,
		Group,
		ListTodo,
		Plus,
		RotateCcw,
		SlidersHorizontal,
		SquareDashed,
		Trophy,
		X
	} from '@lucide/svelte';
	import { api, unwrap, type Schema } from '$lib/api';
	import { realtime } from '$lib/api/events';
	import CategoryBadge from '$lib/components/domain/CategoryBadge.svelte';
	import Page from '$lib/components/shell/Page.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
	import EmptyState from '$lib/components/ui/EmptyState.svelte';
	import GroupHeader from '$lib/components/ui/GroupHeader.svelte';
	import Kbd from '$lib/components/ui/Kbd.svelte';
	import List from '$lib/components/ui/List.svelte';
	import SkeletonList from '$lib/components/ui/SkeletonList.svelte';
	import { toast } from '$lib/components/ui/toast';
	import LoadError from '$lib/features/common/LoadError.svelte';
	import { copyChallengeLink, markSolved } from '$lib/features/challenges/actions';
	import CreateAgentsDialog from '$lib/features/agents/CreateAgentsDialog.svelte';
	import ChallengeFormDialog from '$lib/features/challenges/ChallengeFormDialog.svelte';
	import ChallengeRow from '$lib/features/challenges/ChallengeRow.svelte';
	import {
		activeFilterCount,
		GROUPING_LABEL,
		ListDisplayStore,
		ORDERING_DEFAULT_DIRECTION,
		ORDERING_LABEL,
		type Grouping,
		type Ordering
	} from '$lib/features/challenges/display.svelte';
	import ListToolbar from '$lib/features/challenges/ListToolbar.svelte';
	import { buildList, type ListEntry } from '$lib/features/challenges/listModel';
	import { onMergeEvent, unmergeChallenge } from '$lib/features/challenges/merge';
	import MergeDialog, { type MergeItem } from '$lib/features/challenges/MergeDialog.svelte';
	import ProgressStateIcon from '$lib/features/challenges/ProgressStateIcon.svelte';
	import { useCommands, useListNavigation, useShortcut } from '$lib/keyboard';
	import { app } from '$lib/stores/app.svelte';
	import { debounce } from '$lib/utils';
	import { Resource } from '$lib/utils/resource.svelte';

	type Row = Schema<'ChallengeSummary'>;

	const competitionId = $derived(page.params.competitionId ?? '');
	const scopeCategory = $derived(page.url.searchParams.get('category'));

	// The competition you look at becomes the current one (sidebar, overview).
	$effect(() => {
		if (competitionId) app.selectCompetition(competitionId);
	});

	const competition = $derived(app.competitions.find((c) => c.id === competitionId) ?? null);
	const competitionDetail = new Resource(() =>
		unwrap(api.GET('/competitions/{competitionId}', { params: { path: { competitionId } } }))
	);
	const comp = $derived(competition ?? competitionDetail.data ?? null);
	const provider = $derived(comp ? comp.provider_kind !== 'manual' : false);
	/** Mark solved / Reopen exists only in manual competitions (else Done comes from sync). */
	const manual = $derived(comp?.provider_kind === 'manual');

	const challenges = new Resource(() =>
		unwrap(
			api.GET('/competitions/{competitionId}/challenges', { params: { path: { competitionId } } })
		).then((r) => r.items)
	);

	$effect(() => {
		void competitionId;
		untrack(() => {
			challenges.clear();
			void challenges.reload();
			if (!competition) void competitionDetail.reload();
		});
	});

	const rows = $derived(challenges.data ?? []);
	const categories = $derived(
		[...new Set(rows.map((r) => r.category))].sort((a, b) =>
			a.localeCompare(b, undefined, { sensitivity: 'base' })
		)
	);

	// Display options persist per competition.
	const display = $derived(new ListDisplayStore(competitionId));
	let query = $state('');
	let displayOpen = $state(false);
	let searchEl = $state<HTMLInputElement | null>(null);

	const effectiveDisplay = $derived.by(() => {
		const d = display.value;
		// Grouping by category inside a category scope is a single group: use progress instead.
		return scopeCategory && d.grouping === 'category' ? { ...d, grouping: 'progress' as const } : d;
	});
	const list = $derived(buildList(rows, effectiveDisplay, { query, scopeCategory }));
	const groups = $derived(list.groups.filter((g) => g.entries.length > 0));
	const attentionCount = $derived(rows.filter((r) => r.attention.length > 0).length);
	const hideCategory = $derived(!!scopeCategory || effectiveDisplay.grouping === 'category');

	const visibleEntries = $derived(
		groups.flatMap((g) => (display.isCollapsed(g.key) ? [] : g.entries))
	);
	const visibleRows = $derived(visibleEntries.map((e) => e.challenge));

	const nav = useListNavigation<Row>({
		items: () => visibleRows,
		getId: (r) => r.id,
		onOpen: (r) => goto(`/challenges/${r.id}`),
		group: 'Challenge list'
	});

	// Live updates: any change in this competition refetches the rows (cheap, not paginated).
	const refresh = debounce(() => void challenges.reload({ silent: true }), 400);
	$effect(() => {
		const id = competitionId;
		const mine = (e: { competition_id: string | null }) => e.competition_id === id;
		const offs = [
			realtime.on('challenge.created', (e) => mine(e) && refresh()),
			realtime.on('challenge.updated', (e) => mine(e) && refresh()),
			realtime.on('participation.updated', (e) => mine(e) && refresh()),
			realtime.on('message.created', (e) => mine(e) && refresh()),
			realtime.on('sync.completed', (e) => mine(e) && refresh()),
			realtime.on('agent.assigned', () => refresh()),
			// Open flags raise the `flag_pending` attention reason.
			realtime.on('flag.created', (e) => mine(e) && refresh()),
			realtime.on('flag.updated', (e) => mine(e) && refresh()),
			onMergeEvent(() => refresh()),
			realtime.onReconnect(() => refresh())
		];
		// The server's progress states are time-based (active turns stalled without an event).
		const timer = setInterval(() => refresh(), 60_000);
		return () => {
			offs.forEach((off) => off());
			clearInterval(timer);
			refresh.cancel();
		};
	});

	// ----- actions -------------------------------------------------------------------------

	/**
	 * Manual competitions: Mark solved / Mark unsolved (optimistic, reverted on failure).
	 * Imported challenges answer 409 `provider-managed`: their solved state comes from sync.
	 */
	async function setSolved(ids: string[], solved: boolean) {
		if (!manual || !ids.length) return false;
		const before = new Map(rows.filter((r) => ids.includes(r.id)).map((r) => [r.id, r]));
		challenges.set(
			rows.map((r) =>
				ids.includes(r.id)
					? solved
						? { ...r, status: 'solved' as const, progress_state: 'done' as const, attention: [] }
						: { ...r, status: 'unsolved' as const }
					: r
			)
		);
		const failed = await markSolved(ids, solved);
		if (failed.length) {
			challenges.set(
				(challenges.data ?? []).map((r) => (failed.includes(r.id) ? (before.get(r.id) ?? r) : r))
			);
		}
		refresh();
	}

	/** Target of the bulk actions: the selection, else the focused row. */
	function targetIds(): string[] {
		if (nav.selected.size) return [...nav.selected];
		return nav.focusedId ? [nav.focusedId] : [];
	}

	/** Bulk bar: offer Mark unsolved only when everything selected is marked solved. */
	const selectionSolved = $derived(
		nav.selected.size > 0 &&
			rows.filter((r) => nav.selected.has(r.id)).every((r) => r.status === 'solved')
	);

	let mergeOpen = $state(false);
	let mergeSources = $state<MergeItem[]>([]);
	function openMerge(ids = targetIds()) {
		const sources = rows.filter((r) => ids.includes(r.id)).map((r) => ({ id: r.id, name: r.name }));
		if (!sources.length) return false;
		mergeSources = sources;
		mergeOpen = true;
	}

	let unmergeRow = $state<Row | null>(null);
	let unmergeOpen = $state(false);
	const unmergePrimary = $derived.by(() => {
		const id = unmergeRow?.merged_into_id;
		return rows.find((r) => r.id === id) ?? null;
	});
	async function confirmUnmerge() {
		if (!unmergeRow) return;
		try {
			await unmergeChallenge(unmergeRow.id);
			toast.success(`${unmergeRow.name} has its own workspace again`);
			refresh();
		} catch (e) {
			toast.error('Could not unmerge', { description: e instanceof Error ? e.message : undefined });
			throw e;
		}
	}

	let createOpen = $state(false);

	// "Create agents for selected": one agent per selected challenge (merged ones resolve to
	// their workspace primary on the server).
	let agentsOpen = $state(false);
	let agentChallengeIds = $state<string[]>([]);
	function openCreateAgents(ids = targetIds()) {
		if (!ids.length) return false;
		agentChallengeIds = ids;
		agentsOpen = true;
	}

	// `?new=1` (sidebar rail "New challenge") opens the form on manual competitions;
	// `?attention=1` (sidebar "Needs attention") turns the attention filter on.
	$effect(() => {
		const params = page.url.searchParams;
		const create = params.get('new') && manual;
		const attention = params.get('attention') === '1';
		if (!create && !attention) return;
		untrack(() => {
			if (create) createOpen = true;
			if (attention) display.setFilters({ attention: true });
		});
		void goto(page.url.pathname, { replaceState: true, noScroll: true, keepFocus: true });
	});

	function focusRow(id: string) {
		// Make sure the target is visible (expand its group), then focus it.
		const group = groups.find((g) => g.entries.some((e) => e.challenge.id === id));
		if (group && display.isCollapsed(group.key)) display.setCollapsed(group.key, false);
		nav.focus(id);
	}

	// ----- keyboard ------------------------------------------------------------------------

	useShortcut({
		id: 'list:merge',
		keys: 'm',
		description: 'Merge focused or selected into…',
		group: 'Challenge list',
		handler: () => openMerge()
	});
	useShortcut({
		id: 'list:display',
		keys: 'v',
		description: 'Display options',
		group: 'Challenge list',
		handler: () => {
			displayOpen = !displayOpen;
		}
	});
	useShortcut({
		id: 'list:select-all',
		keys: 'mod+a',
		description: 'Select all visible',
		group: 'Challenge list',
		handler: () => nav.selectAll()
	});

	useCommands(() => {
		const d = display.value;
		return [
			...(manual
				? [
						{
							id: 'list.mark-solved',
							label: 'Mark solved',
							group: 'Challenge list',
							icon: CircleCheck,
							priority: 10,
							when: () => targetIds().length > 0,
							run: () => void setSolved(targetIds(), true)
						},
						{
							id: 'list.mark-unsolved',
							label: 'Mark unsolved',
							group: 'Challenge list',
							icon: RotateCcw,
							keywords: ['reopen', 'not solved'],
							priority: 10,
							when: () =>
								targetIds().some((id) => rows.find((r) => r.id === id)?.status === 'solved'),
							run: () => void setSolved(targetIds(), false)
						}
					]
				: []),
			{
				id: 'list.create-agents',
				label: 'Create agents for selected…',
				group: 'Challenge list',
				icon: Bot,
				keywords: ['agent', 'assign', 'new agent'],
				priority: 9,
				when: () => targetIds().length > 0,
				run: () => openCreateAgents()
			},
			{
				id: 'list.merge',
				label: 'Merge into…',
				group: 'Challenge list',
				icon: GitMerge,
				shortcut: 'm',
				bindShortcut: false,
				priority: 9,
				when: () => targetIds().length > 0,
				run: () => openMerge()
			},
			{
				id: 'list.group',
				label: 'Group by…',
				group: 'Challenge list',
				icon: Group,
				hint: GROUPING_LABEL[d.grouping],
				placeholder: 'Group challenges by…',
				priority: 8,
				children: () =>
					(['progress', 'category', 'none'] as Grouping[]).map((g) => ({
						id: `list.group.${g}`,
						label: GROUPING_LABEL[g],
						hint: d.grouping === g ? 'Current' : undefined,
						run: () => display.update({ grouping: g })
					}))
			},
			{
				id: 'list.sort',
				label: 'Sort by…',
				group: 'Challenge list',
				icon: SlidersHorizontal,
				hint: ORDERING_LABEL[d.ordering],
				placeholder: 'Sort challenges by…',
				priority: 8,
				children: () =>
					(Object.keys(ORDERING_LABEL) as Ordering[]).map((o) => ({
						id: `list.sort.${o}`,
						label: ORDERING_LABEL[o],
						hint: d.ordering === o ? 'Current' : undefined,
						run: () => display.update({ ordering: o, direction: ORDERING_DEFAULT_DIRECTION[o] })
					}))
			},
			{
				id: 'list.filter.active',
				label: d.filters.activeAgents
					? 'Show all challenges (remove agent filter)'
					: 'Filter: has active agents',
				group: 'Challenge list',
				priority: 7,
				run: () => display.setFilters({ activeAgents: !d.filters.activeAgents })
			},
			{
				id: 'list.filter.attention',
				label: d.filters.attention ? 'Remove attention filter' : 'Filter: needs attention',
				group: 'Challenge list',
				keywords: ['stalled', 'blocked', 'blocker'],
				priority: 7,
				run: () => display.setFilters({ attention: !d.filters.attention })
			},
			{
				id: 'list.hide-solved',
				label: d.hideSolved ? 'Show done challenges' : 'Hide done challenges',
				group: 'Challenge list',
				priority: 7,
				run: () => display.update({ hideSolved: !d.hideSolved })
			},
			...(activeFilterCount(d.filters) > 0
				? [
						{
							id: 'list.filter.clear',
							label: 'Clear filters',
							group: 'Challenge list',
							icon: X,
							priority: 7,
							run: () => display.clearFilters()
						}
					]
				: []),
			// Provider-backed competitions get their challenges from sync only.
			...(manual
				? [
						{
							id: 'list.create',
							label: 'New challenge',
							group: 'Challenge list',
							icon: Plus,
							keywords: ['create', 'add', 'manual'],
							priority: 6,
							run: () => (createOpen = true)
						}
					]
				: [])
		];
	});

	const title = $derived(scopeCategory ? `${scopeCategory} challenges` : 'All challenges');
	const filtersActive = $derived(activeFilterCount(display.value.filters) > 0 || !!query.trim());

	function entryKey(entry: ListEntry) {
		return entry.challenge.id;
	}
</script>

<Page
	{title}
	breadcrumbs={[
		{ label: 'Competitions', href: '/competitions', icon: Trophy },
		{ label: comp?.name ?? 'Competition', href: `/competitions/${competitionId}` },
		{ label: scopeCategory ?? 'All challenges' }
	]}
>
	{#snippet heading()}
		<div class="flex min-w-0 items-center gap-2 px-1.5">
			<a
				href="/competitions/{competitionId}"
				class="flex min-w-0 items-center gap-1.5 truncate rounded-sm text-sm text-muted hover:text-fg"
			>
				<Flag class="size-4 shrink-0" />
				<span class="truncate">{comp?.name ?? 'Competition'}</span>
			</a>
			<span class="text-faint">/</span>
			{#if scopeCategory}
				<CategoryBadge category={scopeCategory} variant="dot" size="md" class="font-medium" />
			{:else}
				<span class="flex items-center gap-1.5 text-sm font-medium text-fg">
					<ListTodo class="size-4 text-muted" />All challenges
				</span>
			{/if}
		</div>
	{/snippet}
	{#snippet actions()}
		{#if manual}
			<Button
				variant="ghost"
				size="sm"
				icon={Plus}
				tooltip="New challenge"
				onclick={() => (createOpen = true)}
			>
				New challenge
			</Button>
		{/if}
	{/snippet}
	{#snippet toolbar()}
		<ListToolbar
			{display}
			{categories}
			{scopeCategory}
			bind:query
			bind:displayOpen
			bind:searchEl
			shown={list.shown}
			total={list.total}
			{provider}
			{attentionCount}
		/>
	{/snippet}

	{#if challenges.loading && !challenges.data}
		<SkeletonList rows={14} />
	{:else if challenges.error && !challenges.data}
		<LoadError error={challenges.error} what="challenges" onRetry={() => challenges.reload()} />
	{:else if rows.length === 0}
		<EmptyState
			icon={ListTodo}
			title="No challenges yet"
			description={provider
				? 'Challenges appear here after the first successful sync with the provider.'
				: 'This is a manual competition: add challenges as you discover them.'}
		>
			{#if manual}
				<Button variant="primary" size="sm" icon={Plus} onclick={() => (createOpen = true)}>
					New challenge
				</Button>
			{/if}
			{#if provider}
				<Button size="sm" href="/settings/integrations">Sync settings</Button>
			{/if}
		</EmptyState>
	{:else if list.shown === 0}
		<EmptyState
			icon={SquareDashed}
			title="No matching challenges"
			description="Nothing matches the current filters."
			size="md"
		>
			{#if filtersActive}
				<Button
					size="sm"
					icon={X}
					onclick={() => {
						display.clearFilters();
						display.update({ hideSolved: false });
						query = '';
					}}
				>
					Clear filters
				</Button>
			{/if}
		</EmptyState>
	{:else}
		<List label="Challenges" class="pb-16">
			{#each groups as group (group.key)}
				{@const collapsed = display.isCollapsed(group.key)}
				{#if effectiveDisplay.grouping !== 'none'}
					<GroupHeader
						label={group.label}
						count={group.entries.length}
						open={!collapsed}
						onOpenChange={(open) => display.setCollapsed(group.key, !open)}
						controls="group-{group.key}"
					>
						{#snippet icon()}
							{#if group.progress}
								<ProgressStateIcon state={group.progress} />
							{:else if group.category}
								<CategoryBadge category={group.category} variant="swatch" />
							{/if}
						{/snippet}
						{#snippet actions()}
							{#if manual}
								<Button
									variant="ghost"
									size="xs"
									icon={Plus}
									tooltip="New challenge"
									onclick={() => (createOpen = true)}
								/>
							{/if}
						{/snippet}
					</GroupHeader>
				{/if}
				{#if !collapsed}
					<div id="group-{group.key}">
						{#each group.entries as entry (entryKey(entry))}
							{@const row = entry.challenge}
							<ChallengeRow
								{entry}
								rowProps={nav.rowProps(row)}
								selected={nav.isSelected(row.id)}
								{hideCategory}
								onOpen={() => goto(`/challenges/${row.id}`)}
								onFocus={() => nav.focus(row.id, { dom: false })}
								onToggleSelect={() => nav.toggleSelected(row.id)}
								onMarkSolved={manual
									? (solved) =>
											void setSolved(nav.isSelected(row.id) ? [...nav.selected] : [row.id], solved)
									: undefined}
								onMerge={() => openMerge(nav.isSelected(row.id) ? [...nav.selected] : [row.id])}
								onUnmerge={() => {
									unmergeRow = row;
									unmergeOpen = true;
								}}
								onCopyLink={() => copyChallengeLink(row.id)}
								onShowMergedInto={(id) => {
									if (rows.some((r) => r.id === id) && visibleRows.some((r) => r.id === id))
										focusRow(id);
									else void goto(`/challenges/${id}`);
								}}
							/>
						{/each}
					</div>
				{/if}
			{/each}
		</List>
	{/if}
</Page>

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
			{#if manual}
				{#if selectionSolved}
					<Button
						variant="ghost"
						size="sm"
						icon={RotateCcw}
						onclick={() => void setSolved([...nav.selected], false)}
					>
						Mark unsolved
					</Button>
				{:else}
					<Button
						variant="ghost"
						size="sm"
						icon={CircleCheck}
						onclick={() => void setSolved([...nav.selected], true)}
					>
						Mark solved
					</Button>
				{/if}
			{/if}
			<Button variant="ghost" size="sm" icon={Bot} onclick={() => openCreateAgents()}>
				Create agents for selected
			</Button>
			<Button variant="ghost" size="sm" icon={GitMerge} shortcut="m" onclick={() => openMerge()}>
				Merge into…
			</Button>
			<span class="mx-1 h-4 w-px bg-border"></span>
			<Button variant="ghost" size="sm" onclick={() => nav.selected.clear()}>
				Clear <Kbd keys="esc" variant="subtle" class="ml-1" />
			</Button>
		</div>
	</div>
{/if}

<MergeDialog
	bind:open={mergeOpen}
	sources={mergeSources}
	candidates={rows}
	onMerged={() => {
		nav.selected.clear();
		refresh();
	}}
/>

<ConfirmDialog
	bind:open={unmergeOpen}
	title="Unmerge {unmergeRow?.name ?? 'challenge'}?"
	confirmLabel="Unmerge"
	variant="danger"
	onConfirm={confirmUnmerge}
>
	<p class="text-sm text-muted">
		{unmergeRow?.name} gets its own workspace again and starts with an empty thread and no participants.
		All messages and participations stay with {unmergePrimary?.name ?? 'the primary challenge'}.
	</p>
</ConfirmDialog>

<CreateAgentsDialog
	bind:open={agentsOpen}
	challengeIds={agentChallengeIds}
	onCreated={() => {
		nav.selected.clear();
		refresh();
	}}
/>

<ChallengeFormDialog
	bind:open={createOpen}
	{competitionId}
	{categories}
	defaultCategory={scopeCategory}
	onSaved={(c) => {
		toast.success(`Created ${c.name}`);
		void challenges.reload({ silent: true }).then(() => focusRow(c.id));
		void app.refreshCategories();
	}}
/>
