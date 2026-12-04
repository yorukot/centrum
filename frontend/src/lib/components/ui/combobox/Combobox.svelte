<script lang="ts">
	import { Popover } from 'bits-ui';
	import { ChevronDown } from '@lucide/svelte';
	import type { Snippet } from 'svelte';
	import { cn } from '$lib/utils';
	import { buttonClass } from '../Button.svelte';
	import { menuIconClass } from '../menu/styles';
	import ComboboxList from './ComboboxList.svelte';
	import type { ComboboxOption } from './types';

	interface Props {
		options: ComboboxOption[];
		/** Selected value ('' = none). */
		value?: string;
		onValueChange?: (value: string) => void;
		placeholder?: string;
		searchPlaceholder?: string;
		emptyText?: string;
		/** Allow clicking the selected option again to clear it. */
		allowDeselect?: boolean;
		open?: boolean;
		size?: 'sm' | 'md';
		disabled?: boolean;
		align?: 'start' | 'center' | 'end';
		/** Custom trigger; spread `props` onto a button. */
		trigger?: Snippet<[{ props: Record<string, unknown>; selected: ComboboxOption | undefined }]>;
		/** Custom option rendering (e.g. avatars). */
		item?: Snippet<[{ option: ComboboxOption; selected: boolean }]>;
		/** Content above the search field in the dropdown (e.g. filters). */
		header?: Snippet;
		'aria-label'?: string;
		class?: string;
		contentClass?: string;
	}

	let {
		options,
		value = $bindable(''),
		onValueChange,
		placeholder = 'Select…',
		searchPlaceholder = 'Search…',
		emptyText = 'No results',
		allowDeselect = false,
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

	const selected = $derived(options.find((o) => o.value === value));

	function select(next: string) {
		value = allowDeselect && next === value ? '' : next;
		onValueChange?.(value);
		open = false;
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
					<span class="flex min-w-0 items-center gap-2">
						{#if selected?.icon}<selected.icon class={menuIconClass} />{/if}
						<span class={cn('truncate', !selected && 'text-faint')}>
							{selected?.label ?? placeholder}
						</span>
					</span>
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
				multiple={false}
				isSelected={(v) => v === value}
				onSelect={select}
			/>
		</Popover.Content>
	</Popover.Portal>
</Popover.Root>
