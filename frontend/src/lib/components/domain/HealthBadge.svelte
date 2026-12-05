<script lang="ts">
	import type { AgentHealthState } from '$lib/types/domain';
	import { AGENT_HEALTH_LABEL } from '$lib/types/domain';
	import { cn, type DateInput } from '$lib/utils';
	import Badge from '../ui/Badge.svelte';
	import RelativeTime from '../ui/RelativeTime.svelte';
	import Tooltip from '../ui/Tooltip.svelte';

	/**
	 * A worker's health as its supervisor last reported it: the state, with the note and the
	 * time in the tooltip. Only `stuck` and `crashed` are tinted (warning); red stays for
	 * blocked. `unsupervised`: the supervisor is archived, so nothing reports any more.
	 */
	interface Props {
		health: { state: AgentHealthState; note: string | null; at: DateInput } | null;
		/** The worker's supervisor is archived. */
		unsupervised?: boolean;
		/** Who reported it, for the tooltip. */
		supervisorName?: string | null;
		/** Show "No report yet" when there is no health. Default false (nothing). */
		showEmpty?: boolean;
		class?: string;
	}

	let {
		health,
		unsupervised = false,
		supervisorName = null,
		showEmpty = false,
		class: className
	}: Props = $props();

	const DOT: Record<AgentHealthState, string> = {
		starting: 'var(--info)',
		running: 'var(--success)',
		waiting: 'var(--text-faint)',
		stuck: 'var(--warning)',
		crashed: 'var(--warning)',
		stopped: 'var(--text-faint)'
	};

	const warn = $derived(
		!unsupervised && (health?.state === 'stuck' || health?.state === 'crashed')
	);
	const by = $derived(supervisorName ?? 'its supervisor');
</script>

{#snippet tip()}
	<div class="flex max-w-64 flex-col gap-1 py-0.5">
		{#if unsupervised}
			<p>Its supervisor is archived, so no one reports this worker's health now.</p>
			{#if health}
				<p class="text-muted">
					Last report: {AGENT_HEALTH_LABEL[health.state].toLowerCase()},
					<RelativeTime date={health.at} tooltip={false} />
				</p>
			{/if}
		{:else if health}
			<p class="text-muted">
				Reported by {by}
				<RelativeTime date={health.at} tooltip={false} />
			</p>
			{#if health.note}<p class="break-words whitespace-pre-line">{health.note}</p>{/if}
		{/if}
	</div>
{/snippet}

{#if unsupervised || health}
	<Tooltip body={tip}>
		{#snippet trigger({ props })}
			<span {...props} class={cn('inline-flex shrink-0', className)}>
				{#if unsupervised}
					<Badge variant="outline">Unsupervised</Badge>
				{:else if health}
					<Badge
						tone={warn ? 'warning' : 'neutral'}
						dot
						dotColor={DOT[health.state]}
						aria-label="Health: {AGENT_HEALTH_LABEL[health.state]}"
					>
						{AGENT_HEALTH_LABEL[health.state]}
					</Badge>
				{/if}
			</span>
		{/snippet}
	</Tooltip>
{:else if showEmpty}
	<span class={cn('text-xs text-faint', className)}>No report yet</span>
{/if}
