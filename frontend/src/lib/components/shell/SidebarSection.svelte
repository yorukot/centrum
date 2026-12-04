<script lang="ts">
	import { ChevronRight } from '@lucide/svelte';
	import type { Snippet } from 'svelte';
	import { sidebar } from '$lib/stores/sidebar.svelte';
	import { cn } from '$lib/utils';

	interface Props {
		/** Persisted expanded-state key. */
		id: string;
		title: string;
		/** Hover action next to the title (e.g. "+" to create). */
		action?: Snippet;
		children: Snippet;
		class?: string;
	}

	let { id, title, action, children, class: className }: Props = $props();

	const open = $derived(sidebar.isExpanded(`section:${id}`));
</script>

<section class={cn('mt-4 flex flex-col gap-px', className)}>
	<div class="group/section flex h-7 items-center pr-1">
		<button
			type="button"
			aria-expanded={open}
			onclick={() => sidebar.setExpanded(`section:${id}`, !open)}
			class="flex h-6 min-w-0 items-center gap-1 rounded-md px-2 text-xs font-medium text-faint outline-none select-none hover:text-muted focus-visible:outline-2 focus-visible:outline-focus"
		>
			<span class="truncate">{title}</span>
			<ChevronRight
				class={cn(
					'size-3 opacity-0 transition-[transform,opacity] duration-150 group-hover/section:opacity-100',
					open && 'rotate-90',
					!open && 'opacity-100'
				)}
			/>
		</button>
		<span class="flex-1"></span>
		{#if action}
			<span
				class="opacity-0 transition-opacity group-hover/section:opacity-100 focus-within:opacity-100"
			>
				{@render action()}
			</span>
		{/if}
	</div>
	{#if open}
		{@render children()}
	{/if}
</section>
