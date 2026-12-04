<script lang="ts">
	import { cn } from '$lib/utils';
	import { HARNESS_SUGGESTIONS } from './agents';

	/** One-click harness suggestions under the Harness field (the field stays free text). */
	let { value = $bindable(''), class: className }: { value?: string; class?: string } = $props();
</script>

<div class={cn('flex flex-wrap items-center gap-1', className)}>
	{#each HARNESS_SUGGESTIONS as suggestion (suggestion)}
		<button
			type="button"
			class={cn(
				'h-5 rounded-sm px-1.5 font-mono text-2xs text-muted outline-none hover:bg-surface-hover hover:text-fg focus-visible:outline-2 focus-visible:outline-focus',
				value === suggestion && 'bg-surface-active text-fg'
			)}
			onclick={() => (value = suggestion)}
		>
			{suggestion}
		</button>
	{/each}
</div>
