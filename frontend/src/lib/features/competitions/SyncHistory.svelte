<script lang="ts">
	import { CircleCheck, RefreshCw, TriangleAlert } from '@lucide/svelte';
	import type { Schema } from '$lib/api';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import Tooltip from '$lib/components/ui/Tooltip.svelte';
	import { cn } from '$lib/utils';
	import { SYNC_TRIGGER_LABEL, runDuration, summarizeStats } from './sync';

	/** Recent sync runs, newest first: status, trigger, start, duration, counters, error. */
	interface Props {
		runs: Schema<'SyncRun'>[];
		class?: string;
	}

	let { runs, class: className }: Props = $props();

	let expanded = $state<string | null>(null);
</script>

<div class={cn('flex flex-col', className)}>
	<div
		class="grid h-8 grid-cols-[20px_112px_88px_56px_minmax(0,1fr)] items-center gap-3 border-b border-border px-4 text-2xs font-medium text-faint"
	>
		<span></span>
		<span>Run</span>
		<span>Started</span>
		<span class="text-right">Took</span>
		<span>Result</span>
	</div>
	{#each runs as run (run.id)}
		{@const summary = summarizeStats(run.stats)}
		{@const open = expanded === run.id}
		<div class="border-b border-border last:border-0">
			<button
				type="button"
				class="grid min-h-9 w-full grid-cols-[20px_112px_88px_56px_minmax(0,1fr)] items-center gap-3 px-4 py-1.5 text-left text-xs focus-ring-inset hover:bg-surface-hover disabled:hover:bg-transparent"
				disabled={!run.error}
				aria-expanded={run.error ? open : undefined}
				onclick={() => (expanded = open ? null : run.id)}
			>
				<span class="flex justify-center">
					{#if run.status === 'running'}
						<RefreshCw class="size-3.5 animate-spin text-muted [animation-duration:1.4s]" />
					{:else if run.status === 'succeeded'}
						<CircleCheck class="size-3.5 text-success" />
					{:else}
						<TriangleAlert class="size-3.5 text-danger" />
					{/if}
				</span>
				<span class="flex min-w-0 flex-col">
					<span class="truncate text-fg">{SYNC_TRIGGER_LABEL[run.trigger]}</span>
					{#if run.triggered_by}
						<span class="truncate text-2xs text-faint">by {run.triggered_by.display_name}</span>
					{/if}
				</span>
				<span class="text-muted"><RelativeTime date={run.started_at} /></span>
				<span class="text-right tabular text-muted">
					{run.status === 'running' ? '…' : runDuration(run) || '—'}
				</span>
				<span class="min-w-0">
					{#if run.status === 'failed'}
						<span class="block truncate text-danger">{run.error ?? 'Failed'}</span>
					{:else if run.status === 'running'}
						<span class="text-muted">Running…</span>
					{:else if summary}
						<Tooltip content={summary}>
							{#snippet trigger({ props })}
								<span {...props} class="block truncate text-muted">{summary}</span>
							{/snippet}
						</Tooltip>
					{:else}
						<span class="text-faint">No changes</span>
					{/if}
				</span>
			</button>
			{#if open && run.error}
				<pre
					class="mx-4 mb-2.5 ml-12 rounded-md border border-border bg-bg-subtle px-3 py-2 font-mono text-2xs whitespace-pre-wrap text-fg">{run.error}</pre>
			{/if}
		</div>
	{:else}
		<p class="px-4 py-6 text-center text-sm text-muted">No sync runs yet.</p>
	{/each}
</div>
