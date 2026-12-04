<script lang="ts">
	import Tooltip from '$lib/components/ui/Tooltip.svelte';
	import { cn } from '$lib/utils';

	/**
	 * Small danger dot next to a progress icon, shown only when the challenge is blocked (other
	 * attention reasons are not red); the tooltip lists why (`attentionText`).
	 */
	interface Props {
		reasons: string[];
		blocked?: boolean;
		class?: string;
	}

	let { reasons, blocked = false, class: className }: Props = $props();
</script>

{#if blocked && reasons.length}
	<Tooltip>
		{#snippet body()}
			<span class="flex flex-col gap-0.5">
				<span class="font-medium">Needs attention</span>
				{#each reasons as reason (reason)}<span>{reason}</span>{/each}
			</span>
		{/snippet}
		{#snippet trigger({ props })}
			<span
				{...props}
				role="img"
				aria-label="Needs attention: {reasons.join('; ')}"
				class={cn('grid size-3 shrink-0 place-items-center', className)}
			>
				<span class="size-1.5 rounded-full bg-danger"></span>
			</span>
		{/snippet}
	</Tooltip>
{/if}
