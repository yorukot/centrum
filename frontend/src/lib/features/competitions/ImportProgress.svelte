<script lang="ts">
	import { CircleCheck, LayoutDashboard, ListTodo, Settings, TriangleAlert } from '@lucide/svelte';
	import { api, unwrap, type Schema } from '$lib/api';
	import { realtime } from '$lib/api/events';
	import Button from '$lib/components/ui/Button.svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import Spinner from '$lib/components/ui/Spinner.svelte';
	import { app } from '$lib/stores/app.svelte';
	import { formatInterval, hostOf } from './integration';
	import { runDuration } from './sync';

	/**
	 * Initial import of a freshly created provider competition: polls
	 * GET /competitions/{id}/sync every 2 s (and listens for `sync.completed`) until the
	 * run finishes, then offers to open the challenges.
	 */
	interface Props {
		competition: Schema<'Competition'>;
	}

	let { competition }: Props = $props();

	let status = $state<Schema<'SyncStatus'> | null>(null);
	let pollError = $state<string | null>(null);

	const run = $derived(status?.current_run ?? status?.recent_runs[0] ?? null);
	const phase = $derived(
		run?.status ?? status?.last_sync_status ?? competition.last_sync_status ?? 'running'
	);
	const stats = $derived(run?.stats ?? {});
	const counters = $derived(
		[
			['Challenges', stats.challenges_total],
			['Imported', stats.challenges_created],
			['Solved', stats.solves_updated],
			['Files', stats.attachments_changed]
		].filter((entry): entry is [string, number] => typeof entry[1] === 'number')
	);

	async function poll() {
		try {
			status = await unwrap(
				api.GET('/competitions/{competitionId}/sync', {
					params: { path: { competitionId: competition.id }, query: { limit: 1 } }
				})
			);
			pollError = null;
		} catch (e) {
			pollError = e instanceof Error ? e.message : 'Could not read the sync status';
		}
	}

	$effect(() => {
		void poll();
		const timer = setInterval(() => {
			if (phase === 'running') void poll();
		}, 2000);
		const off = realtime.on('sync.completed', (event) => {
			if (event.data.run.competition_id === competition.id) void poll();
		});
		return () => {
			clearInterval(timer);
			off();
		};
	});

	// Refresh sidebar counts once the import is done.
	$effect(() => {
		if (phase === 'succeeded') {
			void app.refreshCompetitions().then(() => app.refreshCategories());
		}
	});
</script>

<div class="flex flex-col gap-5">
	<div class="flex items-start gap-3">
		<div
			class="grid size-9 shrink-0 place-items-center rounded-lg border border-border bg-bg-subtle"
		>
			{#if phase === 'running'}
				<Spinner size={16} />
			{:else if phase === 'succeeded'}
				<CircleCheck class="size-4 text-success" />
			{:else}
				<TriangleAlert class="size-4 text-danger" />
			{/if}
		</div>
		<div class="flex min-w-0 flex-col gap-0.5">
			<h2 class="text-base font-medium text-fg">
				{#if phase === 'running'}
					Importing challenges…
				{:else if phase === 'succeeded'}
					Import complete
				{:else}
					Import failed
				{/if}
			</h2>
			<p class="text-sm text-muted">
				{#if phase === 'running'}
					Connected to <span class="font-mono text-xs">
						{hostOf(competition.integration?.base_url)}
					</span>. Centrum is reading challenges, files and solves; this usually takes a few
					seconds.
				{:else if phase === 'succeeded'}
					{competition.name} stays in sync every {formatInterval(
						competition.sync_interval_seconds
					)}.
					{#if run?.finished_at}Finished <RelativeTime
							date={run.finished_at}
						/>{#if runDuration(run)}
							in {runDuration(run)}{/if}.{/if}
				{:else}
					The competition was created, but the first sync did not complete. Centrum keeps retrying
					on schedule; check the connection in Integrations.
				{/if}
			</p>
		</div>
	</div>

	{#if counters.length}
		<dl class="grid grid-cols-2 overflow-hidden rounded-lg border border-border sm:grid-cols-4">
			{#each counters as [label, value] (label)}
				<div class="flex flex-col gap-0.5 border-border px-3 py-2.5 not-last:border-r">
					<dt class="text-2xs text-faint">{label}</dt>
					<dd class="tabular text-lg font-medium text-fg">{value}</dd>
				</div>
			{/each}
		</dl>
	{/if}

	{#if phase === 'failed' && (run?.error || status?.last_sync_error)}
		<pre
			class="rounded-md border border-danger/30 bg-danger/6 px-3 py-2 font-mono text-xs whitespace-pre-wrap text-fg">{run?.error ??
				status?.last_sync_error}</pre>
	{/if}
	{#if pollError}
		<p class="text-xs text-muted">Status unavailable: {pollError}</p>
	{/if}

	<div class="flex flex-wrap items-center gap-2">
		<Button
			variant={phase === 'running' ? 'secondary' : 'primary'}
			icon={ListTodo}
			href="/competitions/{competition.id}/challenges"
		>
			Open challenges
		</Button>
		<Button icon={LayoutDashboard} href="/competitions/{competition.id}">Overview</Button>
		{#if phase === 'failed'}
			<Button
				variant="ghost"
				icon={Settings}
				href="/settings/integrations?competition={competition.id}"
			>
				Integration settings
			</Button>
		{/if}
	</div>
</div>
