<script lang="ts">
	import { api, unwrap, type Schema } from '$lib/api';
	import CategoryBadge from '$lib/components/domain/CategoryBadge.svelte';
	import ComboboxList from '$lib/components/ui/combobox/ComboboxList.svelte';
	import Dialog from '$lib/components/ui/Dialog.svelte';
	import ProgressStateIcon from '$lib/features/challenges/ProgressStateIcon.svelte';
	import { app } from '$lib/stores/app.svelte';
	import { assignAgent } from './assignment';

	type Agent = Schema<'Agent'>;
	type Row = Schema<'ChallengeSummary'>;

	/**
	 * Assign or reassign one agent (Agents list, agent page): pick a challenge, the current
	 * competition's first, then the other active competitions'.
	 */
	interface Props {
		open: boolean;
		agent: Pick<Agent, 'id' | 'name' | 'assignment'> | null;
		onAssigned?: (agent: Agent) => void;
	}

	let { open = $bindable(false), agent, onAssigned }: Props = $props();

	let others = $state.raw<Row[]>([]);
	let busy = $state(false);

	// Other active competitions load when the dialog opens (the current one is in `app`).
	$effect(() => {
		if (!open) return;
		const currentId = app.competition?.id;
		const ids = app.competitions.map((c) => c.id).filter((id) => id !== currentId);
		void Promise.all(
			ids.map((competitionId) =>
				unwrap(
					api.GET('/competitions/{competitionId}/challenges', {
						params: { path: { competitionId } }
					})
				)
					.then((r) => r.items)
					.catch(() => [] as Row[])
			)
		).then((lists) => (others = lists.flat()));
	});

	const competitionName = $derived(new Map(app.competitions.map((c) => [c.id, c.name])));
	const rows = $derived(
		[...app.challenges, ...others.filter((r) => r.competition_id !== app.competition?.id)].filter(
			// Merged challenges resolve to their primary: offer the primary only.
			(r) => !r.merged_into_id && r.provider_presence === 'present'
		)
	);
	const byId = $derived(new Map(rows.map((r) => [r.id, r])));
	const options = $derived(
		[...rows]
			// The current competition first; unsolved first within each competition.
			.sort((a, b) => {
				if (a.competition_id !== b.competition_id) {
					if (a.competition_id === app.competition?.id) return -1;
					if (b.competition_id === app.competition?.id) return 1;
					return 0;
				}
				return Number(a.progress_state === 'done') - Number(b.progress_state === 'done');
			})
			.map((r) => ({
				value: r.id,
				label: r.name,
				keywords: [r.category, competitionName.get(r.competition_id) ?? ''],
				group: competitionName.get(r.competition_id) ?? 'Competition',
				description: r.id === agent?.assignment?.challenge_id ? 'current' : undefined
			}))
	);

	async function pick(id: string) {
		const row = byId.get(id);
		if (!row || !agent || busy) return;
		if (row.id === agent.assignment?.challenge_id) {
			open = false;
			return;
		}
		busy = true;
		const updated = await assignAgent(agent, row);
		busy = false;
		if (updated) {
			open = false;
			onAssigned?.(updated);
		}
	}
</script>

<Dialog
	bind:open
	title={agent?.assignment ? `Reassign ${agent.name}` : `Assign ${agent?.name ?? 'agent'}`}
	size="md"
	class="[&>div]:p-0"
>
	<ComboboxList
		{options}
		multiple={false}
		isSelected={(id) => id === agent?.assignment?.challenge_id}
		onSelect={(id) => void pick(id)}
		searchPlaceholder="Pick a challenge…"
		emptyText="No challenges in the active competitions"
	>
		{#snippet item({ option })}
			{@const row = byId.get(option.value)}
			{#if row}
				<ProgressStateIcon state={row.progress_state} />
				<span class="min-w-0 flex-1 truncate">{row.name}</span>
				{#if option.description}
					<span class="text-xs text-faint">{option.description}</span>
				{/if}
				<CategoryBadge category={row.category} variant="dot" class="text-xs text-muted" />
			{/if}
		{/snippet}
	</ComboboxList>
</Dialog>
