<script lang="ts">
	import { X } from '@lucide/svelte';
	import type { Snippet } from 'svelte';
	import type { IconComponent } from './types';
	import { cn } from '$lib/utils';

	interface Props {
		/** Text label (or use children). */
		label?: string;
		icon?: IconComponent;
		/** Leading visual such as an <Avatar size="xs">. */
		leading?: Snippet;
		children?: Snippet;
		/** Shows a remove button. */
		onRemove?: () => void;
		/** Makes the chip itself clickable. */
		onclick?: (event: MouseEvent) => void;
		size?: 'sm' | 'md';
		disabled?: boolean;
		class?: string;
	}

	let {
		label,
		icon: Icon,
		leading,
		children,
		onRemove,
		onclick,
		size = 'md',
		disabled = false,
		class: className
	}: Props = $props();

	const classes = $derived(
		cn(
			'inline-flex max-w-full shrink-0 items-center gap-1.5 rounded-md border border-control-border bg-control text-fg',
			size === 'md' ? 'h-6 pl-1.5 text-xs' : 'h-5 pl-1 text-2xs',
			onRemove ? 'pr-0.5' : size === 'md' ? 'pr-2' : 'pr-1.5',
			!leading && !Icon && (size === 'md' ? 'pl-2' : 'pl-1.5'),
			disabled && 'opacity-50',
			className
		)
	);
</script>

{#snippet body()}
	{@render leading?.()}
	{#if Icon}
		<Icon class="size-3.5 text-muted" />
	{/if}
	<span class="truncate">
		{#if label}{label}{:else}{@render children?.()}{/if}
	</span>
{/snippet}

<span class={classes}>
	{#if onclick}
		<button
			type="button"
			{disabled}
			{onclick}
			class="inline-flex min-w-0 items-center gap-1.5 rounded-sm hover:text-fg"
		>
			{@render body()}
		</button>
	{:else}
		{@render body()}
	{/if}
	{#if onRemove}
		<button
			type="button"
			{disabled}
			onclick={onRemove}
			aria-label={label ? `Remove ${label}` : 'Remove'}
			class="grid size-5 place-items-center rounded-sm text-faint hover:bg-surface-hover hover:text-fg"
		>
			<X class="size-3" />
		</button>
	{/if}
</span>
