<script lang="ts">
	import { untrack } from 'svelte';
	import { X } from '@lucide/svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import { Combobox, MultiSelect, type ComboboxOption } from '$lib/components/ui/combobox';
	import PointsLabel from '$lib/components/domain/PointsLabel.svelte';
	import SegmentedControl from '$lib/components/ui/SegmentedControl.svelte';
	import Switch from '$lib/components/ui/Switch.svelte';
	import { cn } from '$lib/utils';
	import { choiceOption, type ChallengeChoices } from './challenge-choices.svelte';

	/**
	 * "Assign to challenge": searchable, optional; the current competition's challenges come
	 * first, other competitions' are fetched when the list opens. `multiple` picks several
	 * (bulk create assigns them round-robin).
	 */
	interface Props {
		choices: ChallengeChoices;
		/** Selected challenge IDs (at most one unless `multiple`). */
		value?: string[];
		multiple?: boolean;
		/** Shown when nothing is picked. */
		placeholder?: string;
		'aria-label'?: string;
	}

	let {
		choices,
		value = $bindable([]),
		multiple = false,
		placeholder = 'Not assigned',
		'aria-label': ariaLabel = multiple ? 'Assign to challenges' : 'Assign to challenge'
	}: Props = $props();

	let open = $state(false);

	// Other competitions load when the list opens, or right away for a preselected
	// challenge that is not in the current competition.
	$effect(() => {
		const needed = open || value.some((v) => !choices.find(v));
		if (needed) untrack(() => void choices.loadOthers());
	});

	// Dropdown filters: categories (any of), unsolved only (default on), sort by name or points.
	// Selected challenges always stay listed.
	let categories = $state<string[]>([]);
	let unsolvedOnly = $state(true);
	let sortBy = $state<'name' | 'points'>('name');

	const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });
	const allCategories = $derived(
		choices.choices
			.map((c) => c.category)
			.filter((c, i, all): c is string => !!c && all.indexOf(c) === i)
			.sort(collator.compare)
	);
	const options = $derived.by(() => {
		const all = choices.choices;
		// Competition order as listed (current competition first); groups stay together.
		const comps = all.map((c) => c.competitionId).filter((id, i, ids) => ids.indexOf(id) === i);
		return all
			.filter(
				(c) =>
					value.includes(c.id) ||
					((!unsolvedOnly || !c.solved) &&
						(!categories.length || (!!c.category && categories.includes(c.category))))
			)
			.sort(
				(a, b) =>
					comps.indexOf(a.competitionId) - comps.indexOf(b.competitionId) ||
					(sortBy === 'points' ? b.points - a.points : 0) ||
					collator.compare(a.name, b.name)
			)
			.map(choiceOption);
	});
	const filtering = $derived(unsolvedOnly || categories.length > 0);

	const emptyText = $derived(
		choices.loading
			? 'Loading challenges…'
			: filtering && choices.choices.length
				? 'No challenges match the filters'
				: 'No challenges'
	);

	function toggleCategory(category: string) {
		categories = categories.includes(category)
			? categories.filter((c) => c !== category)
			: [...categories, category];
	}
</script>

<!-- Name, category, then points in a right-aligned column so the numbers line up. -->
{#snippet challengeItem({ option }: { option: ComboboxOption; selected: boolean })}
	<span class="min-w-0 flex-1 truncate">{option.label}</span>
	{#if option.description}
		<span class="max-w-[45%] truncate text-xs text-faint">{option.description}</span>
	{/if}
	<PointsLabel points={choices.find(option.value)?.points} class="min-w-14 justify-end" />
{/snippet}

{#snippet filters()}
	<div class="flex flex-col gap-1.5 border-b border-border px-2.5 py-2">
		<div class="flex items-center gap-2">
			<label class="inline-flex items-center gap-1.5 text-xs text-muted select-none">
				<Switch bind:checked={unsolvedOnly} aria-label="Unsolved only" />
				Unsolved only
			</label>
			<span class="flex-1"></span>
			<SegmentedControl
				aria-label="Sort challenges"
				options={[
					{ value: 'name', label: 'Name' },
					{ value: 'points', label: 'Points' }
				]}
				bind:value={() => sortBy, (v) => (sortBy = v as 'name' | 'points')}
				class="h-6"
			/>
		</div>
		{#if allCategories.length > 1}
			<div
				class="no-scrollbar flex items-center gap-1 overflow-x-auto"
				role="group"
				aria-label="Categories"
			>
				{#each allCategories as category (category)}
					{@const on = categories.includes(category)}
					<button
						type="button"
						aria-pressed={on}
						class={cn(
							'h-5 shrink-0 rounded-sm border px-1.5 text-2xs',
							on
								? 'border-accent bg-accent/10 text-fg'
								: 'border-control-border text-muted hover:bg-surface-hover hover:text-fg'
						)}
						onclick={() => toggleCategory(category)}
					>
						{category}
					</button>
				{/each}
			</div>
		{/if}
	</div>
{/snippet}

<div class="flex min-w-0 items-center gap-1">
	{#if multiple}
		<MultiSelect
			{options}
			header={filters}
			bind:value
			bind:open
			{placeholder}
			searchPlaceholder="Search challenges…"
			{emptyText}
			item={challengeItem}
			aria-label={ariaLabel}
			class="min-w-0 flex-1"
			contentClass="w-80"
		/>
	{:else}
		<Combobox
			{options}
			header={filters}
			bind:value={() => value[0] ?? '', (v) => (value = v ? [v] : [])}
			bind:open
			allowDeselect
			{placeholder}
			searchPlaceholder="Search challenges…"
			{emptyText}
			item={challengeItem}
			aria-label={ariaLabel}
			class="min-w-0 flex-1"
			contentClass="w-80"
		/>
	{/if}
	{#if value.length}
		<Button
			variant="ghost"
			size="sm"
			icon={X}
			tooltip={multiple ? 'Clear challenges' : 'Clear challenge'}
			onclick={() => (value = [])}
		/>
	{/if}
</div>
