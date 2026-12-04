<script lang="ts">
	import type { Freshness } from '$lib/types/domain';
	import { cn, type DateInput } from '$lib/utils';
	import RelativeTime from '../ui/RelativeTime.svelte';
	import Tooltip from '../ui/Tooltip.svelte';
	import { formatAbsolute, toDate } from '$lib/utils';

	interface Props {
		/** Computed by the API (`recent` / `stale` / `unknown`). Never derive it in the UI. */
		freshness: Freshness;
		/** The participant's/agent's last_seen_at. */
		lastSeenAt?: DateInput;
		/** Show "last seen 4m ago". Default true; false renders only the dot. */
		showLabel?: boolean;
		size?: 'sm' | 'md';
		class?: string;
	}

	let { freshness, lastSeenAt, showLabel = true, size = 'sm', class: className }: Props = $props();

	const seen = $derived(toDate(lastSeenAt));
	// Wording rule: describe what Centrum observed (requests), never claim the agent is up.
	const explanation = $derived(
		seen
			? `Last API request ${formatAbsolute(seen)}. ${
					freshness === 'stale'
						? 'Stale: no requests recently. The agent may still be working without contacting Centrum.'
						: 'Centrum only sees requests; it cannot observe the agent between them.'
				}`
			: 'No API requests observed yet.'
	);
</script>

{#snippet dot()}
	<span
		aria-hidden="true"
		class={cn(
			'inline-block size-2 shrink-0 rounded-full',
			freshness === 'recent' && 'bg-freshness-recent',
			freshness === 'stale' && 'bg-freshness-stale',
			freshness === 'unknown' && 'border-[1.5px] border-freshness-unknown'
		)}
	></span>
{/snippet}

<Tooltip content={explanation}>
	{#snippet trigger({ props })}
		<span
			{...props}
			class={cn(
				'inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap',
				size === 'sm' ? 'text-xs' : 'text-sm',
				freshness === 'recent' ? 'text-muted' : 'text-faint',
				className
			)}
		>
			{@render dot()}
			{#if showLabel}
				{#if seen}
					<RelativeTime date={seen} prefix="last seen" tooltip={false} />
				{:else}
					<span>not seen yet</span>
				{/if}
			{:else}
				<span class="sr-only">{seen ? 'last seen' : 'not seen yet'}</span>
			{/if}
		</span>
	{/snippet}
</Tooltip>
