<script lang="ts">
	import type { ChallengeStatus, OfficialSolveStatus } from '$lib/types/domain';
	import { cn } from '$lib/utils';
	import Tooltip from '../ui/Tooltip.svelte';
	import { CHALLENGE_STATUS_VISUAL_LABEL, challengeStatusVisual } from './status';

	interface Props {
		status: ChallengeStatus;
		/** Provider result; `solved` wins over the internal status. */
		official?: OfficialSolveStatus;
		/** Pixel size of the glyph. Default 14 (sits in a 16 px icon slot). */
		size?: number;
		/** Show the label in a tooltip on hover. */
		tooltip?: boolean;
		class?: string;
	}

	let {
		status,
		official = 'unknown',
		size = 14,
		tooltip = false,
		class: className
	}: Props = $props();

	const visual = $derived(challengeStatusVisual(status, official));
	const label = $derived(CHALLENGE_STATUS_VISUAL_LABEL[visual]);
	const color = $derived(
		{
			unsolved: 'var(--status-unsolved)',
			solved: 'var(--status-solved)',
			pending: 'var(--status-solved-pending)',
			official: 'var(--status-official)'
		}[visual]
	);
</script>

{#snippet glyph(props: Record<string, unknown>)}
	<svg
		{...props}
		role="img"
		aria-label={label}
		width={size}
		height={size}
		viewBox="0 0 16 16"
		fill="none"
		class={cn('shrink-0', className)}
		style:color
		data-status={visual}
	>
		{#if visual === 'unsolved'}
			<circle cx="8" cy="8" r="6.25" stroke="currentColor" stroke-width="1.5" />
		{:else if visual === 'solved'}
			<circle cx="8" cy="8" r="7" fill="currentColor" />
			<path
				d="m5.1 8.2 1.9 1.9 3.9-4"
				stroke="var(--bg)"
				stroke-width="1.6"
				stroke-linecap="round"
				stroke-linejoin="round"
			/>
		{:else if visual === 'pending'}
			<!-- Dashed ring: solved by the team, not yet confirmed by the provider. -->
			<circle
				cx="8"
				cy="8"
				r="6.25"
				stroke="currentColor"
				stroke-width="1.5"
				stroke-dasharray="2.2 1.73"
				stroke-linecap="round"
			/>
			<path
				d="m5.4 8.1 1.7 1.7 3.5-3.6"
				stroke="currentColor"
				stroke-width="1.6"
				stroke-linecap="round"
				stroke-linejoin="round"
			/>
		{:else}
			<!-- Seal: confirmed by the competition provider. -->
			<g transform="scale(0.6667)">
				<path
					d="M3.85 8.62a4 4 0 0 1 4.78-4.77 4 4 0 0 1 6.74 0 4 4 0 0 1 4.78 4.78 4 4 0 0 1 0 6.74 4 4 0 0 1-4.77 4.78 4 4 0 0 1-6.75 0 4 4 0 0 1-4.78-4.77 4 4 0 0 1 0-6.76Z"
					fill="currentColor"
				/>
				<path
					d="m8.6 12.2 2.4 2.4 4.6-4.7"
					stroke="var(--bg)"
					stroke-width="2.3"
					stroke-linecap="round"
					stroke-linejoin="round"
				/>
			</g>
		{/if}
	</svg>
{/snippet}

{#if tooltip}
	<Tooltip content={label}>
		{#snippet trigger({ props })}
			{@render glyph(props)}
		{/snippet}
	</Tooltip>
{:else}
	{@render glyph({})}
{/if}
