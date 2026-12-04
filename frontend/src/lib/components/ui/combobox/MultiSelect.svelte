<script lang="ts">
	import { Popover } from 'bits-ui';
	import { ChevronDown } from '@lucide/svelte';
	import type { Snippet } from 'svelte';
	import { cn } from '$lib/utils';
	import { buttonClass } from '../Button.svelte';
	import ComboboxList from './ComboboxList.svelte';
	import type { ComboboxOption } from './types';

	interface Props {
		options: ComboboxOption[];
		/** Selected values, in selection order. */
		value?: string[];
		onValueChange?: (value: string[]) => void;
		placeholder?: string;
		searchPlaceholder?: string;
		emptyText?: string;
		/** Upper bound on selected values. */
		max?: number;
		open?: boolean;
		size?: 'sm' | 'md';
		disabled?: boolean;
		align?: 'start' | 'center' | 'end';
		/** Custom trigger (chips field, FilterChip…); spread `props` onto a button. */
		trigger?: Snippet<[{ props: Record<string, unknown>; selected: ComboboxOption[] }]>;
		item?: Snippet<[{ option: ComboboxOption; selected: boolean }]>;
		/** Content above the search field in the dropdown (e.g. filters). */
		header?: Snippet;
		'aria-label'?: string;
		class?: string;
		contentClass?: string;
	}

	let {
		options,
		value = $bindable([]),
		onValueChange,
		placeholder = 'Select…',
		searchPlaceholder = 'Search…',
		emptyText = 'No results',
		max,
		open = $bindable(false),
		size = 'md',
		disabled = false,
		align = 'start',
		trigger,
		item,
		header,
		'aria-label': ariaLabel,
		class: className,
		contentClass
	}: Props = $props();

	const selected = $derived(
		value.map((v) => options.find((o) => o.value === v)).filter((o): o is ComboboxOption => !!o)
	);

	const summary = $derived(
		selected.length === 0
			? placeholder
			: selected.length <= 2
				? selected.map((o) => o.label).join(', ')
				: `${selected[0]?.label ?? ''} +${selected.length - 1}`
	);

	function toggle(v: string) {
		if (value.includes(v)) value = value.filter((x) => x !== v);
		else if (max === undefined || value.length < max) value = [...value, v];
		onValueChange?.(value);
	}

	function clear() {
		value = [];
		onValueChange?.(value);
	}
</script>

<Popover.Root bind:open>
	<Popover.Trigger {disabled}>
		{#snippet child({ props })}
			{#if trigger}
				{@render trigger({ props, selected })}
			{:else}
				<button
					{...props}
					type="button"
					aria-label={ariaLabel}
					class={buttonClass({
						variant: 'secondary',
						size,
						class: cn(
							'justify-between gap-2 font-normal',
							size === 'md' ? 'px-2.5' : 'px-2',
							className
						)
					})}
				>
					<span class={cn('truncate', selected.length === 0 && 'text-faint')}>{summary}</span>
					<ChevronDown class="size-3.5 text-faint" />
				</button>
			{/if}
		{/snippet}
	</Popover.Trigger>
	<Popover.Portal>
		<Popover.Content
			sideOffset={4}
			{align}
			class={cn(
				'z-50 w-64 min-w-(--bits-popover-anchor-width) animate-pop-in overflow-hidden rounded-lg border border-border bg-surface text-fg shadow-popover outline-none',
				contentClass
			)}
		>
			{@render header?.()}
			<ComboboxList
				{options}
				{item}
				{searchPlaceholder}
				{emptyText}
				multiple
				isSelected={(v) => value.includes(v)}
				onSelect={toggle}
			>
				{#snippet footer()}
					{#if value.length > 0}
						<div
							class="flex h-8 items-center justify-between border-t border-border px-2.5 text-xs"
						>
							<span class="tabular text-muted">{value.length} selected</span>
							<button type="button" class="text-muted hover:text-fg" onclick={clear}>Clear</button>
						</div>
					{/if}
				{/snippet}
			</ComboboxList>
		</Popover.Content>
	</Popover.Portal>
</Popover.Root>
