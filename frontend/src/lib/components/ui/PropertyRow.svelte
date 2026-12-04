<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { IconComponent } from './types';
	import { cn } from '$lib/utils';

	interface Props {
		label: string;
		icon?: IconComponent;
		/** The value. For editable values use `<Button variant="ghost" size="sm" class="-ml-2">`. */
		children: Snippet;
		/** Align label to the top for multi-line values (participant lists, objectives). */
		align?: 'center' | 'start';
		class?: string;
	}

	let { label, icon: Icon, children, align = 'center', class: className }: Props = $props();
</script>

<div
	class={cn(
		'grid min-h-8 grid-cols-[96px_minmax(0,1fr)] gap-x-2',
		align === 'center' ? 'items-center' : 'items-start py-1.5',
		className
	)}
>
	<div
		class={cn('flex min-w-0 items-center gap-1.5 text-xs text-muted', align === 'start' && 'h-5')}
	>
		{#if Icon}<Icon class="size-3.5 text-faint" />{/if}
		<span class="truncate">{label}</span>
	</div>
	<div class="flex min-w-0 items-center gap-1.5 text-sm text-fg">
		{@render children()}
	</div>
</div>
