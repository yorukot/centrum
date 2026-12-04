<script lang="ts">
	import { ChevronRight } from '@lucide/svelte';
	import type { Snippet } from 'svelte';
	import type { IconComponent } from '$lib/components/ui/types';
	import { cn } from '$lib/utils';

	interface Props {
		label: string;
		href?: string;
		icon?: IconComponent;
		/** Custom leading visual (category swatch, team mark) in the 16 px icon slot. */
		leading?: Snippet;
		/** Right-aligned count or text. */
		count?: number | string;
		/** Emphasise the count (accent: unread; danger: needs attention). */
		countTone?: 'faint' | 'accent' | 'danger';
		active?: boolean;
		/** Nesting level: 1 indents under a parent item. */
		level?: 0 | 1;
		/** Makes the item a disclosure button for nested items. */
		expandable?: boolean;
		expanded?: boolean;
		onclick?: (event: MouseEvent) => void;
		class?: string;
	}

	let {
		label,
		href,
		icon: Icon,
		leading,
		count,
		countTone = 'faint',
		active = false,
		level = 0,
		expandable = false,
		expanded = $bindable(false),
		onclick,
		class: className
	}: Props = $props();

	const classes = $derived(
		cn(
			'group/item flex h-7 w-full min-w-0 items-center gap-2 rounded-md pr-2 text-sm text-muted outline-none select-none',
			'hover:bg-surface-hover hover:text-fg focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus',
			level === 0 ? 'pl-2' : 'pl-7',
			active && 'bg-surface-active font-medium text-fg hover:bg-surface-active',
			className
		)
	);
</script>

{#snippet body()}
	{#if leading}
		<span class="grid size-4 shrink-0 place-items-center">{@render leading()}</span>
	{:else if Icon}
		<Icon class={cn('size-4', active ? 'text-fg' : 'text-muted group-hover/item:text-fg')} />
	{/if}
	<span class="min-w-0 truncate">{label}</span>
	{#if expandable}
		<ChevronRight
			class={cn(
				'size-3 shrink-0 text-faint transition-transform duration-150',
				expanded && 'rotate-90'
			)}
		/>
	{/if}
	<span class="flex-1"></span>
	{#if count !== undefined && count !== 0 && count !== ''}
		<span
			class={cn(
				'shrink-0 tabular text-xs',
				countTone === 'accent'
					? 'rounded-full bg-accent px-1.5 leading-4 font-medium text-accent-fg'
					: countTone === 'danger'
						? 'rounded-full bg-danger px-1.5 leading-4 font-medium text-danger-fg'
						: 'text-faint'
			)}
		>
			{count}
		</span>
	{/if}
{/snippet}

{#if href && !expandable}
	<a {href} class={classes} aria-current={active ? 'page' : undefined} {onclick}>
		{@render body()}
	</a>
{:else}
	<button
		type="button"
		class={classes}
		aria-expanded={expandable ? expanded : undefined}
		onclick={(event) => {
			if (expandable) expanded = !expanded;
			onclick?.(event);
		}}
	>
		{@render body()}
	</button>
{/if}
