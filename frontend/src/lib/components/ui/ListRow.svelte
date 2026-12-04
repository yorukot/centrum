<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { HTMLAttributes } from 'svelte/elements';
	import { cn } from '$lib/utils';

	type Props = Omit<HTMLAttributes<HTMLElement>, 'children'> & {
		/** Renders the row as a link. */
		href?: string;
		/** Keyboard/pointer focus from ListNavigation. */
		focused?: boolean;
		/** Multi-selection state (x). */
		selected?: boolean;
		/** Mark as the currently open item (e.g. the challenge shown in a split view). */
		current?: boolean;
		disabled?: boolean;
		/** `compact` = 32 px rows. Default 36 px. */
		density?: 'default' | 'compact';
		ref?: HTMLElement | null;
		children: Snippet;
	};

	let {
		href,
		focused = false,
		selected = false,
		current = false,
		disabled = false,
		density = 'default',
		ref = $bindable(null),
		class: className,
		children,
		...rest
	}: Props = $props();

	const classes = $derived(
		cn(
			'group/row relative flex w-full min-w-0 scroll-mt-9 items-center gap-3 px-4 text-sm text-fg outline-none select-none',
			density === 'default' ? 'h-row' : 'h-8',
			'hover:bg-surface-hover data-focused:bg-surface-hover',
			'data-selected:bg-accent-subtle data-selected:hover:bg-accent-subtle',
			'data-current:bg-surface-active',
			// Keyboard focus: accent bar on the leading edge.
			'focus-visible:bg-surface-hover focus-visible:shadow-[inset_2px_0_0_0_var(--accent)]',
			disabled && 'pointer-events-none opacity-50',
			className
		)
	);
</script>

{#if href && !disabled}
	<a
		bind:this={ref}
		{href}
		class={classes}
		data-focused={focused || undefined}
		data-selected={selected || undefined}
		data-current={current || undefined}
		aria-current={current ? 'page' : undefined}
		{...rest}
	>
		{@render children()}
	</a>
{:else}
	<div
		bind:this={ref}
		class={classes}
		data-focused={focused || undefined}
		data-selected={selected || undefined}
		data-current={current || undefined}
		aria-disabled={disabled || undefined}
		{...rest}
	>
		{@render children()}
	</div>
{/if}
