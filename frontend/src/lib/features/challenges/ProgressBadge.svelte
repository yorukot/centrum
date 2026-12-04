<script lang="ts">
	import Tooltip from '$lib/components/ui/Tooltip.svelte';
	import { app } from '$lib/stores/app.svelte';
	import { clock, cn } from '$lib/utils';
	import AttentionMarker from './AttentionMarker.svelte';
	import {
		PROGRESS_LABEL,
		attentionText,
		progressAge,
		progressExplanation,
		type ProgressInput
	} from './progress-state';
	import ProgressStateIcon from './ProgressStateIcon.svelte';

	/**
	 * Read-only progress state (challenge header, properties): icon, label, the stalled age and
	 * the attention marker. The tooltip explains why. Nobody sets it by hand.
	 */
	interface Props {
		challenge: ProgressInput;
		/** Provider name for the explanation ("solved officially on CTFd"). */
		provider?: string | null;
		variant?: 'outline' | 'plain';
		class?: string;
	}

	let { challenge, provider = null, variant = 'outline', class: className }: Props = $props();

	const state = $derived(challenge.progress_state);
	const attention = $derived(attentionText(challenge, clock.now, app.thresholds));
</script>

<span class={cn('inline-flex min-w-0 items-center gap-1.5', className)}>
	<Tooltip
		content={progressExplanation(challenge, clock.now, {
			provider,
			stallAfterSeconds: app.thresholds.stallAfterSeconds
		})}
	>
		{#snippet trigger({ props })}
			<span
				{...props}
				class={cn(
					'inline-flex h-6 min-w-0 items-center gap-1.5 rounded-md text-sm text-fg',
					variant === 'outline' ? 'border border-border px-2 text-xs' : ''
				)}
			>
				<ProgressStateIcon {state} />
				<span class="truncate">{PROGRESS_LABEL[state]}</span>
				{#if state === 'stalled'}
					<span class="tabular text-xs text-warning">{progressAge(challenge, clock.now)}</span>
				{/if}
			</span>
		{/snippet}
	</Tooltip>
	<AttentionMarker reasons={attention} blocked={challenge.attention.includes('blocked')} />
</span>
