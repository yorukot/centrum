<script lang="ts">
	import { cn } from '$lib/utils';

	interface Props {
		points: number | null | undefined;
		/** Append a faint "pts". Default true. */
		unit?: boolean;
		size?: 'sm' | 'md';
		class?: string;
	}

	let { points, unit = true, size = 'sm', class: className }: Props = $props();

	const formatted = $derived(
		points === null || points === undefined ? '—' : new Intl.NumberFormat().format(points)
	);
</script>

<span
	class={cn(
		'inline-flex shrink-0 items-baseline gap-0.5 tabular whitespace-nowrap',
		size === 'sm' ? 'text-xs text-muted' : 'text-sm text-fg',
		className
	)}
	aria-label={points === null || points === undefined ? 'No points' : `${points} points`}
>
	<span>{formatted}</span>
	{#if unit && points !== null && points !== undefined}
		<span class="text-2xs text-faint">pts</span>
	{/if}
</span>
