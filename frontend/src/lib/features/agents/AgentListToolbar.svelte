<script lang="ts">
	import {
		Activity,
		Archive,
		Flag,
		ListFilter,
		Network,
		Search,
		SlidersHorizontal,
		Terminal,
		Trophy,
		Unlink,
		X
	} from '@lucide/svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import MultiSelect from '$lib/components/ui/combobox/MultiSelect.svelte';
	import type { ComboboxOption } from '$lib/components/ui/combobox';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu';
	import FilterChip from '$lib/components/ui/FilterChip.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import Kbd from '$lib/components/ui/Kbd.svelte';
	import * as Popover from '$lib/components/ui/popover';
	import SegmentedControl from '$lib/components/ui/SegmentedControl.svelte';
	import Select from '$lib/components/ui/Select.svelte';
	import Switch from '$lib/components/ui/Switch.svelte';
	import type { IconComponent } from '$lib/components/ui/types';
	import { cn } from '$lib/utils';
	import {
		GROUPING_LABEL,
		GROUPINGS,
		NONE,
		ORDERING_LABEL,
		ORDERINGS,
		STATUS_LABEL,
		STATUSES,
		type AgentFilters,
		type AgentGrouping,
		type AgentListDisplay,
		type AgentOrdering,
		type AgentOwnerScope,
		type AgentStatus
	} from './agent-list';

	interface Props {
		display: AgentListDisplay;
		/** Filter choices from the listed agents (see `filterOptions`). */
		options: {
			challenges: ComboboxOption[];
			competitions: ComboboxOption[];
			harnesses: ComboboxOption[];
			/** Empty when no listed agent has a supervisor. */
			supervisors: ComboboxOption[];
		};
		showArchived: boolean;
		onShowArchivedChange: (value: boolean) => void;
		query?: string;
		shown: number;
		total: number;
		displayOpen?: boolean;
	}

	let {
		display,
		options,
		showArchived,
		onShowArchivedChange,
		query = $bindable(''),
		shown,
		total,
		displayOpen = $bindable(false)
	}: Props = $props();

	const f = $derived(display.filters);
	const statuses = $derived(STATUSES.filter((s) => s !== 'archived' || showArchived));
	const statusOptions = $derived(statuses.map((s) => ({ value: s, label: STATUS_LABEL[s] })));

	/** "Web, Pwn" or "3 challenges"; unknown values (no longer listed) count but have no label. */
	function summary(values: string[], choices: ComboboxOption[], noun: string): string {
		if (values.length > 2) return `${values.length} ${noun}`;
		return values.map((v) => choices.find((c) => c.value === v)?.label ?? 'Unknown').join(', ');
	}

	const filtered = $derived(
		display.owner === 'mine' || display.filterCount > 0 || query.trim() !== ''
	);
	const notAssigned = $derived(f.challenges.includes(NONE));
</script>

{#snippet statusDot(status: AgentStatus)}
	{#if status === 'archived'}
		<Archive class="size-3.5 text-faint" />
	{:else}
		<span
			aria-hidden="true"
			class={cn(
				'inline-block size-2 shrink-0 rounded-full',
				status === 'recent' && 'bg-freshness-recent',
				status === 'stale' && 'bg-freshness-stale',
				status === 'unknown' && 'border-[1.5px] border-freshness-unknown'
			)}
		></span>
	{/if}
{/snippet}

{#snippet filterSub(
	key: Exclude<keyof AgentFilters, 'statuses'>,
	label: string,
	icon: IconComponent,
	choices: ComboboxOption[]
)}
	<DropdownMenu.Sub>
		<DropdownMenu.SubTrigger {icon}>{label}</DropdownMenu.SubTrigger>
		<DropdownMenu.SubContent class="max-h-80 max-w-72 min-w-48 overflow-y-auto">
			{#each choices as choice (choice.value)}
				<DropdownMenu.CheckboxItem
					checked={f[key].includes(choice.value)}
					onCheckedChange={() => display.toggleFilter(key, choice.value)}
					closeOnSelect={false}
				>
					<span class="flex min-w-0 items-baseline gap-1.5">
						<span class={cn('truncate', choice.value === NONE && 'text-muted')}>
							{choice.label}
						</span>
						{#if choice.group}
							<span class="truncate text-2xs text-faint">{choice.group}</span>
						{/if}
					</span>
				</DropdownMenu.CheckboxItem>
			{/each}
		</DropdownMenu.SubContent>
	</DropdownMenu.Sub>
{/snippet}

<Input
	bind:value={query}
	icon={Search}
	size="sm"
	variant="ghost"
	placeholder="Search agents…"
	aria-label="Search agents by name, owner, harness or challenge"
	data-filter-input
	class="w-52 shrink-0"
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

<SegmentedControl
	aria-label="Whose agents"
	options={[
		{ value: 'mine', label: 'Mine' },
		{ value: 'everyone', label: 'Everyone' }
	]}
	bind:value={() => display.owner, (v) => (display.owner = v as AgentOwnerScope)}
	class="shrink-0"
/>

<DropdownMenu.Root>
	<DropdownMenu.Trigger>
		{#snippet child({ props })}
			<Button {...props} variant="ghost" size="sm" icon={ListFilter}>Filter</Button>
		{/snippet}
	</DropdownMenu.Trigger>
	<DropdownMenu.Content class="min-w-56">
		{@render filterSub('challenges', 'Challenge', Flag, options.challenges)}
		{#if options.competitions.length}
			{@render filterSub('competitions', 'Competition', Trophy, options.competitions)}
		{/if}
		{#if options.supervisors.length}
			{@render filterSub('supervisors', 'Supervisor', Network, options.supervisors)}
		{/if}
		{@render filterSub('harnesses', 'Harness', Terminal, options.harnesses)}
		<DropdownMenu.Sub>
			<DropdownMenu.SubTrigger icon={Activity}>Status</DropdownMenu.SubTrigger>
			<DropdownMenu.SubContent class="min-w-44">
				{#each statuses as status (status)}
					<DropdownMenu.CheckboxItem
						checked={f.statuses.includes(status)}
						onCheckedChange={() => display.toggleFilter('statuses', status)}
						closeOnSelect={false}
					>
						<span class="flex items-center gap-2">
							{@render statusDot(status)}{STATUS_LABEL[status]}
						</span>
					</DropdownMenu.CheckboxItem>
				{/each}
			</DropdownMenu.SubContent>
		</DropdownMenu.Sub>
		<DropdownMenu.Separator />
		<DropdownMenu.CheckboxItem
			checked={notAssigned}
			onCheckedChange={() => display.toggleFilter('challenges', NONE)}
		>
			<span class="flex items-center gap-2">
				<Unlink class="size-4 text-muted" />Not assigned
			</span>
		</DropdownMenu.CheckboxItem>
		{#if display.filterCount > 0}
			<DropdownMenu.Separator />
			<DropdownMenu.Item icon={X} onSelect={() => display.clearFilters()}>
				Clear filters
			</DropdownMenu.Item>
		{/if}
	</DropdownMenu.Content>
</DropdownMenu.Root>

<div class="no-scrollbar flex min-w-0 flex-1 items-center gap-1.5 overflow-x-auto">
	{#if f.challenges.length}
		<MultiSelect
			options={options.challenges}
			value={f.challenges}
			onValueChange={(v) => display.setFilters({ challenges: v })}
			searchPlaceholder="Filter challenges…"
		>
			{#snippet trigger({ props })}
				<FilterChip
					field="Challenge"
					icon={Flag}
					operator={f.challenges.length > 1 ? 'is any of' : 'is'}
					value={summary(f.challenges, options.challenges, 'challenges')}
					valueProps={props}
					onRemove={() => display.setFilters({ challenges: [] })}
				/>
			{/snippet}
		</MultiSelect>
	{/if}
	{#if f.competitions.length}
		<MultiSelect
			options={options.competitions}
			value={f.competitions}
			onValueChange={(v) => display.setFilters({ competitions: v })}
		>
			{#snippet trigger({ props })}
				<FilterChip
					field="Competition"
					icon={Trophy}
					operator={f.competitions.length > 1 ? 'is any of' : 'is'}
					value={summary(f.competitions, options.competitions, 'competitions')}
					valueProps={props}
					onRemove={() => display.setFilters({ competitions: [] })}
				/>
			{/snippet}
		</MultiSelect>
	{/if}
	{#if f.supervisors.length}
		<MultiSelect
			options={options.supervisors}
			value={f.supervisors}
			onValueChange={(v) => display.setFilters({ supervisors: v })}
		>
			{#snippet trigger({ props })}
				<FilterChip
					field="Supervisor"
					icon={Network}
					operator={f.supervisors.length > 1 ? 'is any of' : 'is'}
					value={summary(f.supervisors, options.supervisors, 'supervisors')}
					valueProps={props}
					onRemove={() => display.setFilters({ supervisors: [] })}
				/>
			{/snippet}
		</MultiSelect>
	{/if}
	{#if f.harnesses.length}
		<MultiSelect
			options={options.harnesses}
			value={f.harnesses}
			onValueChange={(v) => display.setFilters({ harnesses: v })}
		>
			{#snippet trigger({ props })}
				<FilterChip
					field="Harness"
					icon={Terminal}
					operator={f.harnesses.length > 1 ? 'is any of' : 'is'}
					value={summary(f.harnesses, options.harnesses, 'harnesses')}
					valueProps={props}
					onRemove={() => display.setFilters({ harnesses: [] })}
				/>
			{/snippet}
		</MultiSelect>
	{/if}
	{#if f.statuses.length}
		<MultiSelect
			options={statusOptions}
			value={f.statuses}
			onValueChange={(v) => display.setFilters({ statuses: v as AgentStatus[] })}
		>
			{#snippet trigger({ props })}
				<FilterChip
					field="Status"
					icon={Activity}
					operator={f.statuses.length > 1 ? 'is any of' : 'is'}
					value={summary(f.statuses, statusOptions, 'statuses')}
					valueProps={props}
					onRemove={() => display.setFilters({ statuses: [] })}
				/>
			{/snippet}
			{#snippet item({ option })}
				{@render statusDot(option.value as AgentStatus)}
				<span>{option.label}</span>
			{/snippet}
		</MultiSelect>
	{/if}
	{#if display.filterCount > 0}
		<Button variant="ghost" size="xs" icon={X} onclick={() => display.clearFilters()}>Clear</Button>
	{/if}
</div>

<span class="shrink-0 tabular text-xs text-faint">
	{#if filtered}{shown} of {total}{/if}
	{#if !filtered}{total}{/if}
	{total === 1 ? 'agent' : 'agents'}
</span>

<Popover.Root bind:open={displayOpen}>
	<Popover.Trigger>
		{#snippet child({ props })}
			<Button {...props} size="sm" icon={SlidersHorizontal} tooltip="Display options" shortcut="v">
				Display
			</Button>
		{/snippet}
	</Popover.Trigger>
	<Popover.Content align="end" class="w-72 p-0">
		<div class="grid grid-cols-[72px_1fr] items-center gap-2 p-3">
			<span class="text-xs text-muted">Group by</span>
			<Select
				size="sm"
				options={GROUPINGS.map((g) => ({ value: g, label: GROUPING_LABEL[g] }))}
				value={display.grouping}
				onValueChange={(v) => (display.grouping = v as AgentGrouping)}
				aria-label="Group by"
			/>
			<span class="text-xs text-muted">Sort by</span>
			<Select
				size="sm"
				options={ORDERINGS.map((o) => ({ value: o, label: ORDERING_LABEL[o] }))}
				value={display.ordering}
				onValueChange={(v) => (display.ordering = v as AgentOrdering)}
				aria-label="Sort by"
			/>
		</div>
		<div class="flex flex-col gap-2 border-t border-border p-3">
			<Switch label="Show archived" checked={showArchived} onCheckedChange={onShowArchivedChange} />
		</div>
		<div class="flex items-center justify-between border-t border-border px-3 py-2">
			<span class="text-2xs text-faint">Saved in this browser</span>
			<Button variant="ghost" size="xs" onclick={() => display.reset()}>Reset</Button>
		</div>
	</Popover.Content>
</Popover.Root>
