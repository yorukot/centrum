<script lang="ts">
	import { goto, replaceState } from '$app/navigation';
	import { page } from '$app/state';
	import { untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import {
		ArrowDown,
		Ban,
		Check,
		Construction,
		Copy,
		ExternalLink,
		FlagTriangleRight,
		ListFilter,
		Send,
		Trophy,
		X
	} from '@lucide/svelte';
	import { realtime } from '$lib/api/events';
	import Page from '$lib/components/shell/Page.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import EmptyState from '$lib/components/ui/EmptyState.svelte';
	import Kbd from '$lib/components/ui/Kbd.svelte';
	import List from '$lib/components/ui/List.svelte';
	import Select from '$lib/components/ui/Select.svelte';
	import SkeletonList from '$lib/components/ui/SkeletonList.svelte';
	import * as Tabs from '$lib/components/ui/tabs';
	import { toast } from '$lib/components/ui/toast';
	import LoadError from '$lib/features/common/LoadError.svelte';
	import { FlagActions } from '$lib/features/flags/actions.svelte';
	import DismissFlagDialog from '$lib/features/flags/DismissFlagDialog.svelte';
	import FlagRow from '$lib/features/flags/FlagRow.svelte';
	import {
		FLAG_FILTERS,
		flagFilter,
		isFlagFilter,
		type Flag,
		type FlagFilter
	} from '$lib/features/flags/flags';
	import { FlagListModel } from '$lib/features/flags/list.svelte';
	import { useCommands, useListNavigation, useShortcut, type Command } from '$lib/keyboard';
	import { app } from '$lib/stores/app.svelte';
	import { copyText, debounce } from '$lib/utils';

	/**
	 * The team's flag list: every flag agents proposed or humans entered, in every competition.
	 * Open flags wait for a human to submit them to the CTF (or record the verdict by hand) or
	 * to dismiss them. Updates live from `flag.created` / `flag.updated`.
	 */

	const ALL = 'all';

	function readFilter(): FlagFilter {
		const status = page.url.searchParams.get('status');
		return isFlagFilter(status) ? status : 'open';
	}
	function readCompetition(): string {
		return page.url.searchParams.get('competition') || ALL;
	}

	let filter = $state<FlagFilter>(untrack(readFilter));
	let competition = $state<string>(untrack(readCompetition));

	const list = new FlagListModel(untrack(() => queryFor(filter, competition)));

	function queryFor(f: FlagFilter, c: string) {
		return { statuses: flagFilter(f).statuses, competitionId: c === ALL ? null : c };
	}

	/** Keep `?status=` / `?competition=` in the URL (shareable, survives reload). */
	function syncUrl() {
		const url = new URL(page.url);
		if (filter === 'open') url.searchParams.delete('status');
		else url.searchParams.set('status', filter);
		if (competition === ALL) url.searchParams.delete('competition');
		else url.searchParams.set('competition', competition);
		if (url.search !== page.url.search) replaceState(url, page.state);
	}

	function setFilter(next: FlagFilter) {
		if (next === filter) return;
		filter = next;
		syncUrl();
		void reload();
	}

	function setCompetition(next: string) {
		if (next === competition) return;
		competition = next;
		syncUrl();
		void reload();
	}

	function reload() {
		expanded.clear();
		nav.selected.clear();
		return list.setQuery(queryFor(filter, competition));
	}

	// Links that change the query while the page is open (palette, sidebar with `?status=`).
	$effect(() => {
		const f = readFilter();
		const c = readCompetition();
		untrack(() => {
			if (f === filter && c === competition) return;
			filter = f;
			competition = c;
			void reload();
		});
	});

	// First load.
	$effect(() => {
		void app.teamId;
		untrack(() => void list.load());
	});

	const counts = $derived(list.counts);
	// The page's own counts are the freshest: keep the sidebar badge in step with the Open tab.
	$effect(() => {
		if (counts && competition === ALL) app.openFlagCount = counts.open;
	});
	const option = $derived(flagFilter(filter));
	const competitions = $derived(app.competitions);
	const showCompetition = $derived(competitions.length > 1 && competition === ALL);
	const competitionOptions = $derived([
		{ value: ALL, label: 'All competitions' },
		...competitions.map((c) => ({ value: c.id, label: c.name }))
	]);
	const competitionName = $derived(competitions.find((c) => c.id === competition)?.name ?? null);
	const unavailable = $derived(
		!list.loaded && !!list.error && (list.error.status === 404 || list.error.status === 501)
	);

	// ----- rows --------------------------------------------------------------------------------

	const expanded = new SvelteSet<string>();
	/** Flags that just arrived or were linked to (briefly emphasised). */
	const highlighted = new SvelteSet<string>();

	function highlight(id: string) {
		highlighted.add(id);
		setTimeout(() => highlighted.delete(id), 2500);
	}

	function toggle(id: string) {
		if (expanded.has(id)) expanded.delete(id);
		else expanded.add(id);
	}

	const refreshCounts = debounce(() => void list.refreshCounts(), 400);

	const actions = new FlagActions({
		onChange: (flag) => {
			list.patch(flag);
			refreshCounts();
		},
		onStale: () => void list.load({ silent: true })
	});

	const nav = useListNavigation<Flag>({
		items: () => list.items,
		getId: (f) => f.id,
		onOpen: (f) => toggle(f.id),
		group: 'Flags'
	});

	// Drop selections that are no longer listed (filter change, reload).
	$effect(() => {
		const ids = new Set(list.items.map((f) => f.id));
		untrack(() => {
			for (const id of nav.selected) if (!ids.has(id)) nav.selected.delete(id);
		});
	});

	const focused = $derived(list.items.find((f) => f.id === nav.focusedId) ?? null);
	const selectedFlags = $derived(nav.selectedItems);
	const dismissable = $derived(selectedFlags.filter((f) => actions.can(f, 'dismiss')));

	/** Target of `d`: the selection, else the focused flag. */
	function dismissTargets(): Flag[] {
		if (nav.selected.size) return nav.selectedItems;
		return focused ? [focused] : [];
	}

	// ----- realtime ----------------------------------------------------------------------------

	$effect(() => {
		const offs = [
			realtime.on('flag.created', (e) => {
				if (list.apply(e.data.flag)) highlight(e.data.flag.id);
				refreshCounts();
			}),
			realtime.on('flag.updated', (e) => {
				list.apply(e.data.flag);
				refreshCounts();
			}),
			realtime.onReconnect(() => void list.load({ silent: true }))
		];
		return () => {
			offs.forEach((off) => off());
			refreshCounts.cancel();
		};
	});

	// ----- deep link: ?flag=<id> (the proposal toast's Review action) ---------------------------

	let revealing = false;
	$effect(() => {
		const target = page.url.searchParams.get('flag');
		if (!target || !list.loaded || revealing) return;
		revealing = true;
		untrack(() => void reveal(target));
	});

	async function reveal(id: string) {
		try {
			for (let i = 0; i < 5 && !list.items.some((f) => f.id === id) && list.cursor; i++) {
				await list.loadMore();
			}
			if (!list.items.some((f) => f.id === id) && filter !== 'all') {
				// No longer open (someone else handled it): look for it among all flags.
				filter = 'all';
				await list.setQuery(queryFor(filter, competition));
				for (let i = 0; i < 5 && !list.items.some((f) => f.id === id) && list.cursor; i++) {
					await list.loadMore();
				}
			}
			if (list.items.some((f) => f.id === id)) {
				expanded.add(id);
				highlight(id);
				nav.focus(id);
			} else {
				toast('That flag is not in the list any more');
			}
		} finally {
			const url = new URL(page.url);
			url.searchParams.delete('flag');
			if (filter !== 'open') url.searchParams.set('status', filter);
			replaceState(url, page.state);
			revealing = false;
		}
	}

	// ----- keyboard ----------------------------------------------------------------------------

	useShortcut({
		id: 'flags:submit',
		keys: 's',
		description: 'Submit the focused flag',
		group: 'Flags',
		handler: () =>
			focused && actions.can(focused, 'submit') ? void actions.submit(focused) : false
	});
	useShortcut({
		id: 'flags:correct',
		keys: 'y',
		description: 'Mark the focused flag correct',
		group: 'Flags',
		handler: () =>
			focused && actions.can(focused, 'correct') ? void actions.verdict(focused, 'correct') : false
	});
	useShortcut({
		id: 'flags:incorrect',
		keys: 'n',
		description: 'Mark the focused flag incorrect',
		group: 'Flags',
		handler: () =>
			focused && actions.can(focused, 'incorrect')
				? void actions.verdict(focused, 'incorrect')
				: false
	});
	useShortcut({
		id: 'flags:dismiss',
		keys: 'd',
		description: 'Dismiss focused or selected…',
		group: 'Flags',
		handler: () => actions.askDismiss(dismissTargets())
	});
	useShortcut({
		id: 'flags:open-challenge',
		keys: 'o',
		description: 'Open the flag’s challenge',
		group: 'Flags',
		handler: () => (focused ? void goto(`/challenges/${focused.challenge.id}`) : false)
	});
	useShortcut({
		id: 'flags:select-all',
		keys: 'mod+a',
		description: 'Select all listed flags',
		group: 'Flags',
		when: () => list.items.length > 0,
		handler: () => nav.selectAll()
	});

	useCommands(() => {
		const f = focused;
		const flagCommands: Command[] = f
			? [
					{
						id: 'flags.submit-focused',
						label: `Submit ${short(f.value)}`,
						group: 'Flags',
						icon: Send,
						keywords: ['submit', 'send', 'ctf'],
						shortcut: 's',
						bindShortcut: false,
						priority: 10,
						when: () => actions.can(f, 'submit'),
						run: () => void actions.submit(f)
					},
					{
						id: 'flags.correct-focused',
						label: `Mark ${short(f.value)} correct`,
						group: 'Flags',
						icon: Check,
						keywords: ['verdict', 'accepted'],
						shortcut: 'y',
						bindShortcut: false,
						priority: 10,
						when: () => actions.can(f, 'correct'),
						run: () => void actions.verdict(f, 'correct')
					},
					{
						id: 'flags.incorrect-focused',
						label: `Mark ${short(f.value)} incorrect`,
						group: 'Flags',
						icon: X,
						keywords: ['verdict', 'rejected', 'wrong'],
						shortcut: 'n',
						bindShortcut: false,
						priority: 10,
						when: () => actions.can(f, 'incorrect'),
						run: () => void actions.verdict(f, 'incorrect')
					},
					{
						id: 'flags.dismiss-focused',
						label: `Dismiss ${short(f.value)}…`,
						group: 'Flags',
						icon: Ban,
						keywords: ['reject'],
						shortcut: 'd',
						bindShortcut: false,
						priority: 9,
						when: () => nav.selected.size === 0 && actions.can(f, 'dismiss'),
						run: () => actions.askDismiss(f)
					},
					{
						id: 'flags.copy-focused',
						label: `Copy ${short(f.value)}`,
						group: 'Flags',
						icon: Copy,
						keywords: ['clipboard', 'value'],
						priority: 8,
						run: async () => {
							if (await copyText(f.value)) toast.success('Flag copied');
						}
					},
					{
						id: 'flags.open-challenge',
						label: `Open ${f.challenge.name}`,
						group: 'Flags',
						icon: ExternalLink,
						shortcut: 'o',
						bindShortcut: false,
						priority: 8,
						href: `/challenges/${f.challenge.id}`
					}
				]
			: [];
		return [
			...flagCommands,
			{
				id: 'flags.dismiss-selected',
				label: `Dismiss ${dismissable.length} selected ${dismissable.length === 1 ? 'flag' : 'flags'}…`,
				group: 'Flags',
				icon: Ban,
				priority: 9,
				when: () => dismissable.length > 0,
				run: () => actions.askDismiss(dismissable)
			},
			{
				id: 'flags.filter',
				label: 'Show flags…',
				group: 'Flags',
				icon: ListFilter,
				hint: option.label,
				keywords: ['filter', 'open', 'correct', 'incorrect', 'dismissed', 'status'],
				placeholder: 'Show which flags…',
				priority: 7,
				children: () =>
					FLAG_FILTERS.map((o) => ({
						id: `flags.filter.${o.value}`,
						label: o.label,
						hint: o.value === filter ? 'Current' : counts ? String(o.count(counts)) : undefined,
						run: () => setFilter(o.value)
					}))
			},
			...(competitions.length > 1
				? [
						{
							id: 'flags.competition',
							label: 'Filter by competition…',
							group: 'Flags',
							icon: Trophy,
							hint: competitionName ?? 'All',
							placeholder: 'Choose a competition…',
							priority: 7,
							children: () =>
								competitionOptions.map((o) => ({
									id: `flags.competition.${o.value}`,
									label: o.label,
									hint: o.value === competition ? 'Current' : undefined,
									run: () => setCompetition(o.value)
								}))
						}
					]
				: [])
		];
	});

	function short(value: string): string {
		return value.length > 32 ? `${value.slice(0, 31)}…` : value;
	}
</script>

<Page breadcrumbs={[{ label: 'Flags', icon: FlagTriangleRight }]}>
	{#snippet toolbar()}
		<Tabs.Root bind:value={() => filter, (v) => setFilter(v as FlagFilter)}>
			<Tabs.List variant="pill" aria-label="Flag status">
				{#each FLAG_FILTERS as o (o.value)}
					<Tabs.Trigger value={o.value} count={counts ? o.count(counts) : undefined}>
						{o.label}
					</Tabs.Trigger>
				{/each}
			</Tabs.List>
		</Tabs.Root>
		<span class="flex-1"></span>
		{#if competitions.length > 1}
			<Select
				size="sm"
				options={competitionOptions}
				value={competition}
				onValueChange={(v) => setCompetition(v)}
				aria-label="Competition"
				class="w-52"
			/>
		{/if}
	{/snippet}

	{#if unavailable}
		<EmptyState
			icon={Construction}
			title="Flags are not available yet"
			description="This Centrum server has no flag list yet. Once it does, flags your agents propose wait here for someone to submit or dismiss them."
		/>
	{:else if list.loading && !list.loaded}
		<SkeletonList rows={8} />
	{:else if list.error && !list.loaded}
		<LoadError error={list.error} what="flags" onRetry={() => void list.load()} />
	{:else if list.items.length === 0}
		{#if counts && counts.total === 0}
			<EmptyState
				icon={FlagTriangleRight}
				title={competitionName ? `No flags in ${competitionName} yet` : 'No flags yet'}
				description="Agents propose the flags they find here; nothing reaches the CTF until someone submits it. You can also enter a flag on a challenge's page (f)."
			>
				{#if competition !== ALL}
					<Button size="sm" onclick={() => setCompetition(ALL)}>All competitions</Button>
				{/if}
			</EmptyState>
		{:else}
			<EmptyState
				icon={FlagTriangleRight}
				title={option.empty.title}
				description={option.empty.description}
			>
				{#if filter !== 'all'}
					<Button size="sm" onclick={() => setFilter('all')}>Show all flags</Button>
				{/if}
			</EmptyState>
		{/if}
	{:else}
		<List label="Flags" class="pb-16">
			{#each list.items as flag (flag.id)}
				<FlagRow
					{flag}
					{actions}
					rowProps={nav.rowProps(flag)}
					showChallenge
					{showCompetition}
					shortcuts
					expanded={expanded.has(flag.id)}
					highlighted={highlighted.has(flag.id)}
					selected={nav.isSelected(flag.id)}
					onToggle={() => {
						nav.focus(flag.id, { dom: false });
						toggle(flag.id);
					}}
					onToggleSelect={(range) =>
						range ? nav.selectRange(flag.id) : nav.toggleSelected(flag.id)}
				/>
			{/each}
			<div class="flex h-12 items-center justify-center gap-3 text-xs text-faint">
				{#if list.cursor}
					<Button
						variant="ghost"
						size="sm"
						icon={ArrowDown}
						loading={list.loadingMore}
						onclick={() => void list.loadMore()}
					>
						Load more
					</Button>
				{/if}
				{#if counts}
					<span class="tabular">
						{list.items.length} of {Math.max(option.count(counts), list.items.length)}
					</span>
				{/if}
			</div>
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
			<Button
				variant="ghost"
				size="sm"
				icon={Ban}
				shortcut="d"
				disabled={dismissable.length === 0}
				tooltip={dismissable.length === 0 ? 'Only open flags can be dismissed' : undefined}
				onclick={() => actions.askDismiss(dismissable)}
			>
				Dismiss {dismissable.length || ''}…
			</Button>
			<span class="mx-1 h-4 w-px bg-border"></span>
			<Button variant="ghost" size="sm" onclick={() => nav.selected.clear()}>
				Clear <Kbd keys="esc" variant="subtle" class="ml-1" />
			</Button>
		</div>
	</div>
{/if}

<DismissFlagDialog
	bind:open={actions.dismissOpen}
	flags={actions.dismissTargets}
	onConfirm={async (message) => {
		await actions.dismiss(message);
		nav.selected.clear();
	}}
/>
