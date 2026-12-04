<script lang="ts">
	import Tooltip from '$lib/components/ui/Tooltip.svelte';
	import { cn } from '$lib/utils';
	import type { Schema } from '$lib/api';
	import { PROGRESS_LABEL, type ProgressState } from './progress-state';

	/**
	 * Glyph of a challenge's automatic progress state. Each state has its own shape, not just
	 * a colour: hollow circle (no one), half-filled circle (in progress), ring with a pause
	 * mark (stalled), filled check (done).
	 */
	interface Props {
		state: ProgressState;
		/** Pixel size of the glyph. Default 14 (sits in a 16 px icon slot). */
		size?: number;
		/** Tooltip text (see `progressTooltip`); omit for none (e.g. when the row has one). */
		tooltip?: string;
		/** Attention reasons as text (`attentionText`), listed in the tooltip. */
		attention?: string[];
		/**
		 * The raw reasons, in the same order as `attention`. Only `blocked` is shown in red: it
		 * adds a danger dot on the icon's corner and colours its tooltip line.
		 */
		reasons?: Schema<'AttentionReason'>[];
		/** Ring around the attention dot; match the background. */
		ringClass?: string;
		class?: string;
	}

	let {
		state,
		size = 14,
		tooltip,
		attention = [],
		reasons = [],
		ringClass = 'ring-bg',
		class: className
	}: Props = $props();

	const blocked = $derived(reasons.includes('blocked'));

	const color = $derived(
		{
			idle: 'var(--status-unsolved)',
			active: 'var(--status-in-progress)',
			stalled: 'var(--warning)',
			done: 'var(--status-solved)'
		}[state]
	);
</script>

{#snippet glyph(props: Record<string, unknown>)}
	{#if blocked}
		<span {...props} class={cn('relative inline-grid shrink-0 place-items-center', className)}>
			{@render svg({}, '')}
			<span
				role="img"
				aria-label="Blocked: {attention.join('; ')}"
				class={cn(
					'absolute -top-0.5 -right-0.5 size-[7px] rounded-full bg-danger ring-[1.5px]',
					ringClass
				)}
			></span>
		</span>
	{:else}
		{@render svg(props, className)}
	{/if}
{/snippet}

{#snippet svg(props: Record<string, unknown>, extra: string | undefined)}
	<svg
		{...props}
		role="img"
		aria-label={tooltip ?? PROGRESS_LABEL[state]}
		width={size}
		height={size}
		viewBox="0 0 16 16"
		fill="none"
		class={cn('shrink-0', extra)}
		style:color
		data-progress={state}
	>
		{#if state === 'idle'}
			<circle cx="8" cy="8" r="6.25" stroke="currentColor" stroke-width="1.5" />
		{:else if state === 'active'}
			<circle cx="8" cy="8" r="6.25" stroke="currentColor" stroke-width="1.5" />
			<path d="M8 4.25a3.75 3.75 0 0 1 0 7.5z" fill="currentColor" />
		{:else if state === 'stalled'}
			<circle cx="8" cy="8" r="6.25" stroke="currentColor" stroke-width="1.5" />
			<path
				d="M6.5 5.75v4.5M9.5 5.75v4.5"
				stroke="currentColor"
				stroke-width="1.6"
				stroke-linecap="round"
			/>
		{:else}
			<circle cx="8" cy="8" r="7" fill="currentColor" />
			<path
				d="m5.1 8.2 1.9 1.9 3.9-4"
				stroke="var(--bg)"
				stroke-width="1.6"
				stroke-linecap="round"
				stroke-linejoin="round"
			/>
		{/if}
	</svg>
{/snippet}

{#if tooltip}
	<Tooltip>
		{#snippet body()}
			<span class="flex flex-col gap-0.5">
				<span>{tooltip}</span>
				{#each attention as reason, i (reason)}
					{@const red = reasons[i] === 'blocked'}
					<span class={cn('flex items-center gap-1.5', red ? 'text-danger' : 'text-muted')}>
						<span class={cn('size-1.5 shrink-0 rounded-full', red ? 'bg-danger' : 'bg-faint')}
						></span>{reason}
					</span>
				{/each}
			</span>
		{/snippet}
		{#snippet trigger({ props })}
			{@render glyph(props)}
		{/snippet}
	</Tooltip>
{:else}
	{@render glyph({})}
{/if}
