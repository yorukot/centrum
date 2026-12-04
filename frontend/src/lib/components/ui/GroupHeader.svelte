<script lang="ts">
	import { ChevronRight } from '@lucide/svelte';
	import type { Snippet } from 'svelte';
	import { cn } from '$lib/utils';

	interface Props {
		label: string;
		count?: number;
		/** Expanded state; bind to collapse the group's rows. */
		open?: boolean;
		onOpenChange?: (open: boolean) => void;
		/** Leading visual, e.g. <ChallengeStatusIcon> or <CategoryBadge variant="dot">. */
		icon?: Snippet;
		/** Makes the label a link (the chevron still toggles the group). */
		href?: string;
		/** Secondary text after the count, e.g. "Competition · 300 pts". */
		meta?: Snippet;
		/** Right side actions (shown on hover), e.g. an add button. */
		actions?: Snippet;
		/** id of the element containing the group's rows (for aria-controls). */
		controls?: string;
		/** Stick to the top of the scroll container. Default true. */
		sticky?: boolean;
		class?: string;
	}

	let {
		label,
		count,
		open = $bindable(true),
		onOpenChange,
		icon,
		href,
		meta,
		actions,
		controls,
		sticky = true,
		class: className
	}: Props = $props();

	function toggle() {
		open = !open;
		onOpenChange?.(open);
	}
</script>

<div
	class={cn(
		'group/header z-10 flex h-9 items-center gap-1 border-b border-border bg-bg-subtle pr-2 pl-2',
		sticky && 'sticky top-0',
		className
	)}
>
	{#if href}
		<button
			type="button"
			aria-expanded={open}
			aria-controls={controls}
			aria-label="{open ? 'Collapse' : 'Expand'} {label}"
			onclick={toggle}
			class="flex h-7 shrink-0 items-center gap-2 rounded-md px-2 text-sm focus-ring-inset hover:bg-surface-hover"
		>
			<ChevronRight
				class={cn('size-3.5 text-faint transition-transform duration-150', open && 'rotate-90')}
			/>
			{@render icon?.()}
		</button>
		<a
			{href}
			class="-ml-1.5 flex h-7 min-w-0 items-center rounded-md px-1.5 text-sm font-medium text-fg focus-ring-inset hover:underline"
		>
			<span class="truncate">{label}</span>
		</a>
		{#if count !== undefined}
			<span class="tabular text-xs text-faint">{count}</span>
		{/if}
	{:else}
		<button
			type="button"
			aria-expanded={open}
			aria-controls={controls}
			onclick={toggle}
			class="flex h-7 min-w-0 items-center gap-2 rounded-md px-2 text-sm focus-ring-inset hover:bg-surface-hover"
		>
			<ChevronRight
				class={cn('size-3.5 text-faint transition-transform duration-150', open && 'rotate-90')}
			/>
			{@render icon?.()}
			<span class="truncate font-medium text-fg">{label}</span>
			{#if count !== undefined}
				<span class="tabular text-xs text-faint">{count}</span>
			{/if}
		</button>
	{/if}
	{#if meta}
		<span class="ml-1.5 flex min-w-0 items-center gap-1.5 truncate text-xs text-faint">
			{@render meta()}
		</span>
	{/if}
	<div class="flex-1"></div>
	{#if actions}
		<div
			class="flex items-center gap-0.5 opacity-0 group-hover/header:opacity-100 focus-within:opacity-100"
		>
			{@render actions()}
		</div>
	{/if}
</div>
