<script lang="ts">
	import { X } from '@lucide/svelte';
	import type { IconComponent } from './types';
	import { cn } from '$lib/utils';

	interface Props {
		/** Field name: "Category", "Status", "Agent". */
		field: string;
		icon?: IconComponent;
		/** "is", "is any of", "is not"… Omit to hide the segment. */
		operator?: string;
		/** Summary of the chosen values: "Web, Pwn" or "3 categories". */
		value: string;
		/**
		 * Props for the value button — pass a Popover/Combobox trigger's `props` here so
		 * clicking the value opens the picker.
		 */
		valueProps?: Record<string, unknown>;
		onOperatorClick?: () => void;
		onRemove?: () => void;
		class?: string;
	}

	let {
		field,
		icon: Icon,
		operator,
		value,
		valueProps = {},
		onOperatorClick,
		onRemove,
		class: className
	}: Props = $props();

	const segment = 'flex h-full items-center gap-1.5 px-2 whitespace-nowrap';
</script>

<div
	class={cn(
		'inline-flex h-6 shrink-0 items-stretch divide-x divide-border overflow-hidden rounded-md border border-control-border bg-control text-xs shadow-xs',
		className
	)}
>
	<span class={cn(segment, 'text-muted')}>
		{#if Icon}<Icon class="size-3.5" />{/if}
		{field}
	</span>
	{#if operator}
		{#if onOperatorClick}
			<button
				type="button"
				class={cn(segment, 'text-muted hover:overlay-hover hover:text-fg')}
				onclick={onOperatorClick}
			>
				{operator}
			</button>
		{:else}
			<span class={cn(segment, 'text-muted')}>{operator}</span>
		{/if}
	{/if}
	<button
		type="button"
		class={cn(
			segment,
			'max-w-64 font-medium text-fg hover:overlay-hover data-[state=open]:overlay-active'
		)}
		{...valueProps}
	>
		<span class="truncate">{value}</span>
	</button>
	{#if onRemove}
		<button
			type="button"
			aria-label="Remove {field} filter"
			class="grid w-6 place-items-center text-faint hover:overlay-hover hover:text-fg"
			onclick={onRemove}
		>
			<X class="size-3" />
		</button>
	{/if}
</div>
