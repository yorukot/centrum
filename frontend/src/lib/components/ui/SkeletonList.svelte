<script lang="ts">
	import Skeleton from './Skeleton.svelte';

	interface Props {
		/** Number of placeholder rows. */
		rows?: number;
		/** Show a trailing meta column (time/points). */
		meta?: boolean;
	}

	let { rows = 8, meta = true }: Props = $props();

	// Deterministic, varied widths so the placeholder looks like real content.
	const widths = ['w-56', 'w-40', 'w-72', 'w-48', 'w-64', 'w-36', 'w-52', 'w-44'];
</script>

<div aria-busy="true" aria-label="Loading" class="flex flex-col">
	{#each Array.from({ length: rows }, (_, i) => i) as i (i)}
		<div class="flex h-row items-center gap-3 px-4">
			<Skeleton class="size-3.5 rounded-full" />
			<Skeleton class="h-3 {widths[i % widths.length]}" />
			<div class="flex-1"></div>
			{#if meta}
				<Skeleton class="h-3 w-12" />
				<Skeleton class="h-3 w-8" />
			{/if}
		</div>
	{/each}
</div>
