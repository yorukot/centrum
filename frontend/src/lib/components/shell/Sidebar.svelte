<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import {
		ArrowDownWideNarrow,
		Bot,
		ChevronRight,
		CircleAlert,
		Flag,
		FlagTriangleRight,
		LayoutDashboard,
		ListTodo,
		NotebookText,
		PanelLeft,
		Settings,
		Trophy,
		Users
	} from '@lucide/svelte';
	import type { Schema } from '$lib/api';
	import Button from '$lib/components/ui/Button.svelte';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu';
	import Tooltip from '$lib/components/ui/Tooltip.svelte';
	import ProgressStateIcon from '$lib/features/challenges/ProgressStateIcon.svelte';
	import {
		attentionText,
		progressAge,
		progressTooltip,
		type ProgressState
	} from '$lib/features/challenges/progress-state';
	import { app } from '$lib/stores/app.svelte';
	import { Persisted } from '$lib/stores/persisted.svelte';
	import { sidebar } from '$lib/stores/sidebar.svelte';
	import { clock, cn } from '$lib/utils';
	import Logo from './Logo.svelte';
	import SidebarItem from './SidebarItem.svelte';
	import SidebarSection from './SidebarSection.svelte';
	import WorkspaceMenu from './WorkspaceMenu.svelte';
	import type { ShellData } from './types';

	type Challenge = Schema<'ChallengeSummary'>;

	interface Props {
		shell: ShellData;
		/** Owner or admin: the workspace menu offers "Invite members". */
		canInvite?: boolean;
		onLogout?: () => void;
	}

	let { shell, canInvite = false, onLogout }: Props = $props();

	const path = $derived(page.url.pathname);
	const competition = $derived(shell.competition);
	const competitionBase = $derived(competition ? `/competitions/${competition.id}` : '');

	// Expanded state is persisted per item; settings auto-expands on its routes.
	let competitionOpen = $derived(sidebar.isExpanded('item:competition'));
	let doneOpen = $derived(sidebar.isExpanded('item:challenges-done'));
	let settingsOpen = $derived(
		sidebar.isExpanded('item:settings', false) || path.startsWith('/settings')
	);

	const settingsItems = [
		{ href: '/settings/general', label: 'General' },
		{ href: '/settings/integrations', label: 'Integrations' },
		{ href: '/settings/api-tokens', label: 'API tokens' },
		{ href: '/settings/appearance', label: 'Appearance' }
	];

	interface ChallengeItem {
		challenge: Challenge;
		state: ProgressState;
		merged: number;
		/** Attention reasons, one line each (empty when none). */
		attention: string[];
	}

	// Sidebar challenge list view: sort, status filter and category filter (persisted).
	type ChallengeSort = 'name' | 'points-desc' | 'points-asc' | 'recent';
	type StatusFilter = 'all' | 'in-progress' | 'not-started';
	const SORTS: { value: ChallengeSort; label: string; short: string }[] = [
		{ value: 'name', label: 'Name', short: 'Name' },
		{ value: 'points-desc', label: 'Points, high to low', short: 'Points ↓' },
		{ value: 'points-asc', label: 'Points, low to high', short: 'Points ↑' },
		{ value: 'recent', label: 'Recent activity', short: 'Recent' }
	];
	const STATUS_FILTERS: { value: StatusFilter; label: string }[] = [
		{ value: 'all', label: 'All' },
		{ value: 'in-progress', label: 'In progress' },
		{ value: 'not-started', label: 'Not started' }
	];
	const challengeSort = new Persisted<ChallengeSort>(
		'centrum:sidebar-challenge-sort',
		'name',
		(v): v is ChallengeSort => SORTS.some((s) => s.value === v)
	);
	const statusFilter = new Persisted<StatusFilter>(
		'centrum:sidebar-challenge-status',
		'all',
		(v): v is StatusFilter => STATUS_FILTERS.some((s) => s.value === v)
	);
	/** Selected categories per competition; empty or missing means every category. */
	const categoryFilter = new Persisted<Record<string, string[]>>(
		'centrum:sidebar-challenge-categories',
		{},
		(v): v is Record<string, string[]> => typeof v === 'object' && v !== null && !Array.isArray(v)
	);

	const byName = (a: Challenge, b: Challenge) =>
		a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' });
	function compare(a: Challenge, b: Challenge): number {
		switch (challengeSort.current) {
			case 'points-desc':
				return b.points - a.points || byName(a, b);
			case 'points-asc':
				return a.points - b.points || byName(a, b);
			case 'recent': {
				const ta = a.last_progress_at ? Date.parse(a.last_progress_at) : 0;
				const tb = b.last_progress_at ? Date.parse(b.last_progress_at) : 0;
				return tb - ta || byName(a, b);
			}
			default:
				return byName(a, b);
		}
	}

	// Workspace primaries only; done ones go to their own group at the bottom.
	// The server computes the states; `clock.now` only keeps the ages current.
	const items = $derived.by(() => {
		const now = clock.now;
		return (competition?.challenges ?? [])
			.filter((c) => !c.merged_into_id)
			.map((c): ChallengeItem => ({
				challenge: c,
				state: c.progress_state,
				merged: c.merged_count,
				attention: attentionText(c, now, app.thresholds)
			}));
	});

	/** Categories of this competition with their challenge counts, alphabetical. */
	const categories = $derived.by(() => {
		const counts: Record<string, number> = {};
		for (const { challenge } of items) {
			const name = challenge.category || 'Uncategorized';
			counts[name] = (counts[name] ?? 0) + 1;
		}
		return Object.entries(counts)
			.map(([name, count]) => ({ name, count }))
			.sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }));
	});
	/** Selected categories that still exist in this competition. */
	const selectedCategories = $derived.by(() => {
		const stored = (competition && categoryFilter.current[competition.id]) || [];
		return stored.filter((name) => categories.some((c) => c.name === name));
	});
	function setCategory(name: string, on: boolean) {
		if (!competition) return;
		const next = on ? [...selectedCategories, name] : selectedCategories.filter((n) => n !== name);
		categoryFilter.current = { ...categoryFilter.current, [competition.id]: next };
	}
	function clearFilters() {
		statusFilter.current = 'all';
		if (competition) categoryFilter.current = { ...categoryFilter.current, [competition.id]: [] };
	}

	const visible = $derived.by(() => {
		const status = statusFilter.current;
		const cats = selectedCategories;
		return items
			.filter((i) => {
				if (cats.length && !cats.includes(i.challenge.category || 'Uncategorized')) return false;
				if (status === 'in-progress') return i.state === 'active' || i.state === 'stalled';
				if (status === 'not-started') return i.state === 'idle';
				return true;
			})
			.sort((a, b) => compare(a.challenge, b.challenge));
	});
	const filtered = $derived(statusFilter.current !== 'all' || selectedCategories.length > 0);
	const showPoints = $derived(challengeSort.current.startsWith('points'));
	const viewLabel = $derived.by(() => {
		const parts = [SORTS.find((s) => s.value === challengeSort.current)?.short ?? 'Name'];
		if (statusFilter.current !== 'all')
			parts.push(STATUS_FILTERS.find((s) => s.value === statusFilter.current)?.label ?? '');
		if (selectedCategories.length === 1) parts.push(selectedCategories[0] ?? '');
		else if (selectedCategories.length > 1) parts.push(`${selectedCategories.length} categories`);
		return parts.join(' · ');
	});

	const open = $derived(visible.filter((i) => i.state !== 'done'));
	/** Workspace primaries with attention reasons (computed by the server). */
	const attentionCount = $derived(items.filter((i) => i.challenge.attention.length > 0).length);
	/** Red only when something is actually blocked. */
	const anyBlocked = $derived(items.some((i) => i.challenge.attention.includes('blocked')));
	const done = $derived(visible.filter((i) => i.state === 'done'));

	/** The challenge open in the main panel (its primary when it is merged into another). */
	const currentId = $derived.by(() => {
		const match = /^\/challenges\/([^/]+)/.exec(path);
		if (!match) return null;
		const row = competition?.challenges.find((c) => c.id === match[1]);
		return row?.merged_into_id || match[1];
	});
</script>

{#snippet challengeRow(item: ChallengeItem)}
	{@const c = item.challenge}
	{@const active = c.id === currentId}
	<Tooltip side="right" sideOffset={10}>
		{#snippet body()}
			<span class="flex flex-col gap-0.5">
				<span>{progressTooltip(c, clock.now)}</span>
				{#each item.attention as reason, i (reason)}
					{@const red = c.attention[i] === 'blocked'}
					<span class={cn('flex items-center gap-1.5', red ? 'text-danger' : 'text-muted')}>
						<span class={cn('size-1.5 shrink-0 rounded-full', red ? 'bg-danger' : 'bg-faint')}
						></span>{reason}
					</span>
				{/each}
			</span>
		{/snippet}
		{#snippet trigger({ props })}
			<a
				{...props}
				href="/challenges/{c.id}"
				aria-current={active ? 'page' : undefined}
				class={cn(
					'group/item flex h-7 w-full min-w-0 shrink-0 items-center gap-2 rounded-md pr-2 pl-7 text-[13px] text-muted outline-none select-none',
					'hover:bg-surface-hover hover:text-fg focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus',
					item.state === 'done' && 'text-faint',
					active && 'bg-surface-active font-medium text-fg hover:bg-surface-active'
				)}
			>
				<span class="grid size-4 shrink-0 place-items-center">
					<ProgressStateIcon
						state={item.state}
						size={13}
						attention={item.attention}
						reasons={c.attention}
						ringClass="ring-bg"
					/>
				</span>
				<span class="min-w-0 truncate">{c.name}</span>
				{#if item.merged > 0}
					<span class="shrink-0 tabular text-2xs text-faint">+{item.merged}</span>
				{/if}
				<span class="flex-1"></span>
				{#if item.state === 'stalled'}
					<span class="shrink-0 tabular text-2xs text-warning">{progressAge(c, clock.now)}</span>
				{/if}
				{#if c.attention.includes('flag_pending')}
					<!-- An agent proposed a flag: jump straight to the challenge's flags to review it. -->
					<span
						role="presentation"
						title="Flag waiting for review"
						class="grid size-4 shrink-0 cursor-pointer place-items-center rounded text-accent-text hover:bg-accent/15"
						onclick={(e) => {
							e.preventDefault();
							e.stopPropagation();
							void goto(`/challenges/${c.id}?flags=1`);
						}}
					>
						<FlagTriangleRight class="size-3.5" strokeWidth={2.25} />
					</span>
				{/if}
				{#if showPoints}
					<span class="shrink-0 tabular text-2xs text-faint">{c.points}</span>
				{/if}
			</a>
		{/snippet}
	</Tooltip>
{/snippet}

<!-- Sort and filter for the sidebar challenge list. -->
{#snippet viewMenu()}
	<DropdownMenu.Root>
		<DropdownMenu.Trigger>
			{#snippet child({ props })}
				<button
					{...props}
					type="button"
					aria-label="Sort and filter challenges"
					class={cn(
						'flex h-6 w-full shrink-0 items-center gap-1.5 rounded-md pr-2 pl-7 text-2xs font-medium text-faint outline-none select-none hover:text-muted focus-visible:outline-2 focus-visible:outline-focus',
						filtered && 'text-accent-text hover:text-accent-text'
					)}
				>
					<ArrowDownWideNarrow class="size-3 shrink-0" />
					<span class="min-w-0 truncate">{viewLabel}</span>
					{#if filtered}
						<span class="ml-auto shrink-0 tabular">{visible.length}/{items.length}</span>
					{/if}
				</button>
			{/snippet}
		</DropdownMenu.Trigger>
		<DropdownMenu.Content class="max-h-[70vh] w-60">
			<DropdownMenu.RadioGroup
				value={challengeSort.current}
				onValueChange={(v) => (challengeSort.current = v as ChallengeSort)}
			>
				<DropdownMenu.GroupHeading>Sort by</DropdownMenu.GroupHeading>
				{#each SORTS as s (s.value)}
					<DropdownMenu.RadioItem value={s.value} closeOnSelect={false}>
						{s.label}
					</DropdownMenu.RadioItem>
				{/each}
			</DropdownMenu.RadioGroup>
			<DropdownMenu.Separator />
			<DropdownMenu.RadioGroup
				value={statusFilter.current}
				onValueChange={(v) => (statusFilter.current = v as StatusFilter)}
			>
				<DropdownMenu.GroupHeading>Show</DropdownMenu.GroupHeading>
				{#each STATUS_FILTERS as s (s.value)}
					<DropdownMenu.RadioItem value={s.value} closeOnSelect={false}>
						{s.label}
					</DropdownMenu.RadioItem>
				{/each}
			</DropdownMenu.RadioGroup>
			{#if categories.length > 1}
				<DropdownMenu.Separator />
				<DropdownMenu.Group>
					<DropdownMenu.GroupHeading>Categories</DropdownMenu.GroupHeading>
					{#each categories as cat (cat.name)}
						<DropdownMenu.CheckboxItem
							checked={selectedCategories.includes(cat.name)}
							onCheckedChange={(on) => setCategory(cat.name, on)}
						>
							<span class="min-w-0 flex-1 truncate">{cat.name}</span>
							<span class="shrink-0 tabular text-xs text-faint">{cat.count}</span>
						</DropdownMenu.CheckboxItem>
					{/each}
				</DropdownMenu.Group>
			{/if}
			{#if filtered}
				<DropdownMenu.Separator />
				<DropdownMenu.Item onSelect={clearFilters}>Clear filters</DropdownMenu.Item>
			{/if}
		</DropdownMenu.Content>
	</DropdownMenu.Root>
{/snippet}

<nav aria-label="Main" class="flex h-full w-sidebar shrink-0 flex-col border-r border-border bg-bg">
	<div class="flex h-header shrink-0 items-center gap-0.5 pr-1.5 pl-2">
		<a
			href="/"
			class="flex h-8 min-w-0 flex-1 items-center rounded-md px-1.5 outline-none focus-visible:outline-2 focus-visible:outline-focus"
			aria-label="Centrum home"
		>
			<Logo size={22} wordmark />
		</a>
		<Button
			variant="ghost"
			size="sm"
			icon={PanelLeft}
			tooltip="Hide sidebar"
			shortcut="["
			tooltipSide="bottom"
			onclick={() => sidebar.toggle()}
		/>
	</div>

	<div class="flex min-h-0 flex-1 flex-col pt-1">
		<!-- The competition (with its challenge list) scrolls on its own; Workspace stays put. -->
		<div class="min-h-0 shrink overflow-y-auto overscroll-contain px-2 pb-1">
			<SidebarSection id="competitions" title="Competitions" class="mt-0">
				{#if competition}
					<SidebarItem
						icon={Flag}
						label={competition.name}
						expandable
						bind:expanded={() => competitionOpen, (v) => sidebar.setExpanded('item:competition', v)}
					/>
					{#if competitionOpen}
						<SidebarItem
							href={competitionBase}
							icon={LayoutDashboard}
							label="Overview"
							level={1}
							active={path === competitionBase}
						/>
						<SidebarItem
							href="{competitionBase}/challenges"
							icon={ListTodo}
							label="All challenges"
							level={1}
							count={competition.total}
							active={path === `${competitionBase}/challenges`}
						/>
						{#if attentionCount > 0}
							<SidebarItem
								href="{competitionBase}/challenges?attention=1"
								icon={CircleAlert}
								label="Needs attention"
								level={1}
								count={attentionCount}
								countTone={anyBlocked ? 'danger' : 'faint'}
							/>
						{/if}
						{#if items.length}
							{@render viewMenu()}
						{/if}
						{#each open as item (item.challenge.id)}
							{@render challengeRow(item)}
						{/each}
						{#if filtered && !visible.length}
							<button
								type="button"
								onclick={clearFilters}
								class="flex h-7 w-full shrink-0 items-center rounded-md pr-2 pl-7 text-xs text-faint outline-none select-none hover:text-muted focus-visible:outline-2 focus-visible:outline-focus"
							>
								No matches · Clear filters
							</button>
						{/if}
						{#if done.length}
							<button
								type="button"
								aria-expanded={doneOpen}
								onclick={() => sidebar.setExpanded('item:challenges-done', !doneOpen)}
								class="flex h-6 w-full shrink-0 items-center gap-1 rounded-md pr-2 pl-7 text-2xs font-medium text-faint outline-none select-none hover:text-muted focus-visible:outline-2 focus-visible:outline-focus"
							>
								<ChevronRight
									class={cn('size-3 transition-transform duration-150', doneOpen && 'rotate-90')}
								/>
								Done
								<span class="tabular">{done.length}</span>
							</button>
							{#if doneOpen}
								{#each done as item (item.challenge.id)}
									{@render challengeRow(item)}
								{/each}
							{/if}
						{/if}
					{/if}
				{/if}
				<SidebarItem
					href="/competitions"
					icon={Trophy}
					label="All competitions"
					active={path === '/competitions' || path === '/competitions/new'}
				/>
			</SidebarSection>
		</div>

		<div class="shrink-0 px-2 pb-2">
			<SidebarSection id="workspace" title="Workspace" class="mt-3">
				<!-- Flags of every competition; the count is what waits for a human. -->
				<SidebarItem
					href="/flags"
					icon={FlagTriangleRight}
					label="Flags"
					count={shell.openFlags ?? undefined}
					countTone="accent"
					active={path.startsWith('/flags')}
				/>
				<SidebarItem href="/agents" icon={Bot} label="Agents" active={path.startsWith('/agents')} />
				<SidebarItem
					href="/members"
					icon={Users}
					label="Members"
					active={path.startsWith('/members')}
				/>
				<SidebarItem
					href="/prompts"
					icon={NotebookText}
					label="Prompts"
					active={path.startsWith('/prompts')}
				/>
				<SidebarItem
					icon={Settings}
					label="Settings"
					expandable
					bind:expanded={() => settingsOpen, (v) => sidebar.setExpanded('item:settings', v)}
				/>
				{#if settingsOpen}
					{#each settingsItems as item (item.href)}
						<SidebarItem
							href={item.href}
							label={item.label}
							level={1}
							active={path === item.href}
						/>
					{/each}
				{/if}
			</SidebarSection>
		</div>
	</div>

	<div class="shrink-0 border-t border-border p-2">
		<WorkspaceMenu {shell} {canInvite} {onLogout} />
	</div>
</nav>
