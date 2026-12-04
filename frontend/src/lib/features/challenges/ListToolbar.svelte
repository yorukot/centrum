<script lang="ts">
	import {
		ArrowDownNarrowWide,
		ArrowUpNarrowWide,
		BadgeCheck,
		Bot,
		CircleDot,
		CircleSlash,
		ListFilter,
		OctagonAlert,
		Search,
		Shapes,
		SlidersHorizontal,
		X
	} from '@lucide/svelte';
	import CategoryBadge from '$lib/components/domain/CategoryBadge.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import MultiSelect from '$lib/components/ui/combobox/MultiSelect.svelte';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu';
	import FilterChip from '$lib/components/ui/FilterChip.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import Kbd from '$lib/components/ui/Kbd.svelte';
	import * as Popover from '$lib/components/ui/popover';
	import Select from '$lib/components/ui/Select.svelte';
	import Switch from '$lib/components/ui/Switch.svelte';
	import { OFFICIAL_STATUS_LABEL, type OfficialSolveStatus } from '$lib/types/domain';
	import {
		activeFilterCount,
		GROUPING_LABEL,
		ORDERING_DEFAULT_DIRECTION,
		ORDERING_LABEL,
		type Grouping,
		type ListDisplayStore,
		type Ordering
	} from './display.svelte';
	import { PROGRESS_LABEL, PROGRESS_STATES, type ProgressState } from './progress-state';
	import ProgressStateIcon from './ProgressStateIcon.svelte';

	interface Props {
		display: ListDisplayStore;
		/** Categories of the competition (filter options). */
		categories: string[];
		/** `?category=` scope: hides the category filter. */
		scopeCategory: string | null;
		query?: string;
		shown: number;
		total: number;
		/** Provider-backed competition (the official filter and "missing" make sense). */
		provider: boolean;
		/** Challenges that need attention (quick filter chip). */
		attentionCount?: number;
		displayOpen?: boolean;
		searchEl?: HTMLInputElement | null;
	}

	let {
		display,
		categories,
		scopeCategory,
		query = $bindable(''),
		shown,
		total,
		provider,
		attentionCount = 0,
		displayOpen = $bindable(false),
		searchEl = $bindable(null)
	}: Props = $props();

	const d = $derived(display.value);
	const f = $derived(d.filters);
	const OFFICIAL: OfficialSolveStatus[] = ['solved', 'unsolved', 'unknown'];

	const summary = (values: string[], label: (v: string) => string, noun: string) =>
		values.length <= 2 ? values.map(label).join(', ') : `${values.length} ${noun}`;

	const filtered = $derived(activeFilterCount(f) > 0 || query.trim() !== '');

	function toggle<T>(list: T[], value: T): T[] {
		return list.includes(value) ? list.filter((v) => v !== value) : [...list, value];
	}

	const groupingOptions = (['progress', 'category', 'none'] as Grouping[]).map((g) => ({
		value: g,
		label: GROUPING_LABEL[g]
	}));
	const orderingOptions = (Object.keys(ORDERING_LABEL) as Ordering[]).map((o) => ({
		value: o,
		label: ORDERING_LABEL[o]
	}));
</script>

<DropdownMenu.Root>
	<DropdownMenu.Trigger>
		{#snippet child({ props })}
			<Button {...props} variant="ghost" size="sm" icon={ListFilter}>Filter</Button>
		{/snippet}
	</DropdownMenu.Trigger>
	<DropdownMenu.Content class="min-w-56">
		{#if !scopeCategory && categories.length}
			<DropdownMenu.Sub>
				<DropdownMenu.SubTrigger icon={Shapes}>Category</DropdownMenu.SubTrigger>
				<DropdownMenu.SubContent class="min-w-48">
					{#each categories as category (category)}
						<DropdownMenu.CheckboxItem
							checked={f.categories.includes(category)}
							onCheckedChange={() =>
								display.setFilters({ categories: toggle(f.categories, category) })}
							closeOnSelect={false}
						>
							<CategoryBadge {category} variant="dot" size="md" />
						</DropdownMenu.CheckboxItem>
					{/each}
				</DropdownMenu.SubContent>
			</DropdownMenu.Sub>
		{/if}
		<DropdownMenu.Sub>
			<DropdownMenu.SubTrigger icon={CircleDot}>Progress</DropdownMenu.SubTrigger>
			<DropdownMenu.SubContent class="min-w-44">
				{#each PROGRESS_STATES as progress (progress)}
					<DropdownMenu.CheckboxItem
						checked={f.progress.includes(progress)}
						onCheckedChange={() => display.setFilters({ progress: toggle(f.progress, progress) })}
						closeOnSelect={false}
					>
						<span class="flex items-center gap-2">
							<ProgressStateIcon state={progress} />{PROGRESS_LABEL[progress]}
						</span>
					</DropdownMenu.CheckboxItem>
				{/each}
			</DropdownMenu.SubContent>
		</DropdownMenu.Sub>
		{#if provider}
			<DropdownMenu.Sub>
				<DropdownMenu.SubTrigger icon={BadgeCheck}>Official solve</DropdownMenu.SubTrigger>
				<DropdownMenu.SubContent class="min-w-52">
					{#each OFFICIAL as official (official)}
						<DropdownMenu.CheckboxItem
							checked={f.official.includes(official)}
							onCheckedChange={() => display.setFilters({ official: toggle(f.official, official) })}
							closeOnSelect={false}
						>
							{OFFICIAL_STATUS_LABEL[official]}
						</DropdownMenu.CheckboxItem>
					{/each}
				</DropdownMenu.SubContent>
			</DropdownMenu.Sub>
		{/if}
		<DropdownMenu.Separator />
		<DropdownMenu.CheckboxItem
			checked={f.activeAgents}
			onCheckedChange={(v) => display.setFilters({ activeAgents: v })}
		>
			<span class="flex items-center gap-2">
				<Bot class="size-4 text-muted" />Has active agents
			</span>
		</DropdownMenu.CheckboxItem>
		<DropdownMenu.CheckboxItem
			checked={f.attention}
			onCheckedChange={(v) => display.setFilters({ attention: v })}
		>
			<span class="flex items-center gap-2">
				<OctagonAlert class="size-4 text-muted" />Needs attention
			</span>
		</DropdownMenu.CheckboxItem>
		{#if provider}
			<DropdownMenu.CheckboxItem
				checked={f.missing}
				onCheckedChange={(v) => display.setFilters({ missing: v })}
			>
				<span class="flex items-center gap-2">
					<CircleSlash class="size-4 text-muted" />Missing from provider
				</span>
			</DropdownMenu.CheckboxItem>
		{/if}
		{#if activeFilterCount(f) > 0}
			<DropdownMenu.Separator />
			<DropdownMenu.Item icon={X} onSelect={() => display.clearFilters()}>
				Clear filters
			</DropdownMenu.Item>
		{/if}
	</DropdownMenu.Content>
</DropdownMenu.Root>

<div class="no-scrollbar flex min-w-0 flex-1 items-center gap-1.5 overflow-x-auto">
	{#if attentionCount > 0 && !f.attention}
		<button
			type="button"
			class="flex h-6 shrink-0 items-center gap-1.5 rounded-md border border-dashed border-border-strong px-2 text-xs text-muted outline-none hover:border-solid hover:bg-surface-hover hover:text-fg focus-visible:outline-2 focus-visible:outline-focus"
			title="Show only challenges that need a human: a flag to review, blocked, stalled or an unanswered request"
			onclick={() => display.setFilters({ attention: true })}
		>
			<span class="size-1.5 rounded-full bg-faint"></span>
			Needs attention
			<span class="tabular text-faint">{attentionCount}</span>
		</button>
	{/if}
	{#if f.categories.length && !scopeCategory}
		<MultiSelect
			options={categories.map((c) => ({ value: c, label: c }))}
			value={f.categories}
			onValueChange={(v) => display.setFilters({ categories: v })}
			searchPlaceholder="Filter categories…"
		>
			{#snippet trigger({ props })}
				<FilterChip
					field="Category"
					icon={Shapes}
					operator={f.categories.length > 1 ? 'is any of' : 'is'}
					value={summary(f.categories, (v) => v, 'categories')}
					valueProps={props}
					onRemove={() => display.setFilters({ categories: [] })}
				/>
			{/snippet}
			{#snippet item({ option })}
				<CategoryBadge category={option.label} variant="dot" size="md" />
			{/snippet}
		</MultiSelect>
	{/if}
	{#if f.progress.length}
		<MultiSelect
			options={PROGRESS_STATES.map((p) => ({ value: p, label: PROGRESS_LABEL[p] }))}
			value={f.progress}
			onValueChange={(v) => display.setFilters({ progress: v as ProgressState[] })}
		>
			{#snippet trigger({ props })}
				<FilterChip
					field="Progress"
					icon={CircleDot}
					operator={f.progress.length > 1 ? 'is any of' : 'is'}
					value={summary(f.progress, (v) => PROGRESS_LABEL[v as ProgressState], 'states')}
					valueProps={props}
					onRemove={() => display.setFilters({ progress: [] })}
				/>
			{/snippet}
			{#snippet item({ option })}
				<ProgressStateIcon state={option.value as ProgressState} />
				<span>{option.label}</span>
			{/snippet}
		</MultiSelect>
	{/if}
	{#if f.official.length}
		<MultiSelect
			options={OFFICIAL.map((s) => ({ value: s, label: OFFICIAL_STATUS_LABEL[s] }))}
			value={f.official}
			onValueChange={(v) => display.setFilters({ official: v as OfficialSolveStatus[] })}
		>
			{#snippet trigger({ props })}
				<FilterChip
					field="Official"
					icon={BadgeCheck}
					operator={f.official.length > 1 ? 'is any of' : 'is'}
					value={summary(
						f.official,
						(v) => OFFICIAL_STATUS_LABEL[v as OfficialSolveStatus],
						'values'
					)}
					valueProps={props}
					onRemove={() => display.setFilters({ official: [] })}
				/>
			{/snippet}
		</MultiSelect>
	{/if}
	{#if f.activeAgents}
		<FilterChip
			field="Agents"
			icon={Bot}
			value="Recently active"
			onRemove={() => display.setFilters({ activeAgents: false })}
		/>
	{/if}
	{#if f.attention}
		<FilterChip
			field="Needs attention"
			icon={OctagonAlert}
			value="Any reason"
			onRemove={() => display.setFilters({ attention: false })}
		/>
	{/if}
	{#if f.missing}
		<FilterChip
			field="Provider"
			icon={CircleSlash}
			value="Missing"
			onRemove={() => display.setFilters({ missing: false })}
		/>
	{/if}
</div>

{#if filtered}
	<span class="shrink-0 tabular text-xs text-faint">{shown} of {total}</span>
{/if}

<Input
	bind:ref={searchEl}
	bind:value={query}
	size="sm"
	icon={Search}
	placeholder="Filter by name…"
	aria-label="Filter challenges"
	data-filter-input
	class="w-48 shrink-0"
	onkeydown={(e: KeyboardEvent) => {
		if (e.key === 'Escape') {
			if (query) query = '';
			else (e.currentTarget as HTMLInputElement).blur();
			e.stopPropagation();
		}
		if (e.key === 'ArrowDown' || e.key === 'Enter') (e.currentTarget as HTMLInputElement).blur();
	}}
>
	{#snippet trailing()}
		{#if !query}<Kbd keys="/" variant="subtle" />{/if}
	{/snippet}
</Input>

<Popover.Root bind:open={displayOpen}>
	<Popover.Trigger>
		{#snippet child({ props })}
			<Button {...props} size="sm" icon={SlidersHorizontal} tooltip="Display options" shortcut="v">
				Display
			</Button>
		{/snippet}
	</Popover.Trigger>
	<Popover.Content align="end" class="w-72 p-0">
		<div class="flex flex-col gap-3 p-3">
			<div class="grid grid-cols-[88px_1fr] items-center gap-2">
				<span class="text-xs text-muted">Grouping</span>
				<Select
					size="sm"
					options={groupingOptions}
					value={d.grouping}
					onValueChange={(v) => display.update({ grouping: v as Grouping })}
					aria-label="Grouping"
				/>
				<span class="text-xs text-muted">Ordering</span>
				<div class="flex gap-1">
					<Select
						size="sm"
						class="min-w-0 flex-1"
						options={orderingOptions}
						value={d.ordering}
						onValueChange={(v) =>
							display.update({
								ordering: v as Ordering,
								direction: ORDERING_DEFAULT_DIRECTION[v as Ordering]
							})}
						aria-label="Ordering"
					/>
					<Button
						size="sm"
						icon={d.direction === 'asc' ? ArrowUpNarrowWide : ArrowDownNarrowWide}
						tooltip={d.direction === 'asc' ? 'Ascending' : 'Descending'}
						onclick={() => display.update({ direction: d.direction === 'asc' ? 'desc' : 'asc' })}
					/>
				</div>
			</div>
		</div>
		<div class="flex flex-col gap-2 border-t border-border p-3">
			<Switch
				label="Hide done challenges"
				checked={d.hideSolved}
				onCheckedChange={(v) => display.update({ hideSolved: v })}
			/>
		</div>
		<div class="flex items-center justify-between border-t border-border px-3 py-2">
			<span class="text-2xs text-faint">Saved for this competition</span>
			<Button variant="ghost" size="xs" onclick={() => display.reset()}>Reset</Button>
		</div>
	</Popover.Content>
</Popover.Root>
