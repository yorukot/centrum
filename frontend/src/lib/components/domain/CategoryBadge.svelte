<script lang="ts">
	import { categoryHue, cn } from '$lib/utils';

	interface Props {
		/** Category as imported from the provider (dynamic; any string). */
		category: string;
		/** `pill`: bordered label · `dot`: dot + text · `swatch`: dot only. */
		variant?: 'pill' | 'dot' | 'swatch';
		size?: 'sm' | 'md';
		class?: string;
	}

	let { category, variant = 'pill', size = 'sm', class: className }: Props = $props();

	const color = $derived(`oklch(var(--category-l) var(--category-c) ${categoryHue(category)})`);
</script>

{#if variant === 'swatch'}
	<span
		role="img"
		aria-label={category}
		title={category}
		class={cn('inline-block size-2 shrink-0 rounded-full', className)}
		style:background-color={color}
	></span>
{:else}
	<span
		class={cn(
			'inline-flex max-w-full shrink-0 items-center gap-1.5 whitespace-nowrap text-fg',
			variant === 'pill' && 'rounded-full border border-border',
			variant === 'pill' &&
				(size === 'sm' ? 'h-5 pr-2 pl-1.5 text-2xs' : 'h-6 pr-2.5 pl-2 text-xs'),
			variant === 'dot' && (size === 'sm' ? 'text-xs' : 'text-sm'),
			className
		)}
	>
		<span class="size-2 shrink-0 rounded-full" style:background-color={color} aria-hidden="true"
		></span>
		<span class="truncate">{category}</span>
	</span>
{/if}
