<script lang="ts" module>
	import type { IconComponent } from '$lib/components/ui/types';

	export interface Crumb {
		label: string;
		href?: string;
		icon?: IconComponent;
	}
</script>

<script lang="ts">
	import { ChevronRight } from '@lucide/svelte';
	import { cn } from '$lib/utils';

	interface Props {
		items: Crumb[];
		class?: string;
	}

	let { items, class: className }: Props = $props();
</script>

<nav aria-label="Breadcrumb" class={cn('flex min-w-0 items-center', className)}>
	<ol class="flex min-w-0 items-center gap-1">
		{#each items as item, i (i)}
			{@const last = i === items.length - 1}
			<li class={cn('flex min-w-0 items-center gap-1', !last && 'shrink-[2]')}>
				{#if i > 0}
					<ChevronRight class="size-3.5 shrink-0 text-faint" aria-hidden="true" />
				{/if}
				{#if item.href && !last}
					<a
						href={item.href}
						class="flex h-7 min-w-0 items-center gap-1.5 rounded-md px-1.5 text-sm text-muted outline-none hover:bg-surface-hover hover:text-fg focus-visible:outline-2 focus-visible:outline-focus"
					>
						{#if item.icon}<item.icon class="size-4 shrink-0" />{/if}
						<span class="truncate">{item.label}</span>
					</a>
				{:else}
					<span
						class={cn(
							'flex h-7 min-w-0 items-center gap-1.5 px-1.5 text-sm',
							last ? 'font-medium text-fg' : 'text-muted'
						)}
						aria-current={last ? 'page' : undefined}
					>
						{#if item.icon}<item.icon class="size-4 shrink-0 text-muted" />{/if}
						<span class="truncate">{item.label}</span>
					</span>
				{/if}
			</li>
		{/each}
	</ol>
</nav>
