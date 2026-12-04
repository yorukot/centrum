<script lang="ts">
	import type { Snippet } from 'svelte';
	import { cn } from '$lib/utils';

	interface Props {
		/** Section heading, e.g. "Properties", "Agents". */
		title?: string;
		/** Right side of the heading row (count, add button). */
		actions?: Snippet;
		children: Snippet;
		class?: string;
	}

	let { title, actions, children, class: className }: Props = $props();
</script>

<section class={cn('flex flex-col', className)}>
	{#if title || actions}
		<div class="flex h-7 items-center justify-between gap-2">
			{#if title}<h3 class="text-xs font-medium text-muted">{title}</h3>{/if}
			{@render actions?.()}
		</div>
	{/if}
	{@render children()}
</section>
