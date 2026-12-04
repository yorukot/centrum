<script lang="ts">
	import { api, unwrap, type Schema } from '$lib/api';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import ComboboxList from '$lib/components/ui/combobox/ComboboxList.svelte';
	import Dialog from '$lib/components/ui/Dialog.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';
	import { Resource } from '$lib/utils/resource.svelte';
	import { assignAgent } from './assignment';

	type Agent = Schema<'Agent'>;

	/**
	 * Assign an existing agent to a challenge (challenge page). Agents assigned elsewhere are
	 * reassigned: an agent has at most one assignment.
	 */
	interface Props {
		open: boolean;
		challenge: { id: string; name: string };
		onAssigned?: (agent: Agent) => void;
	}

	let { open = $bindable(false), challenge, onAssigned }: Props = $props();

	const agents = new Resource(() => unwrap(api.GET('/agents')).then((r) => r.items));

	$effect(() => {
		if (open) void agents.reload({ silent: !!agents.data });
	});

	const byId = $derived(new Map((agents.data ?? []).map((a) => [a.id, a])));
	const options = $derived(
		(agents.data ?? [])
			.filter((a) => !a.archived_at && a.assignment?.challenge_id !== challenge.id)
			.sort((a, b) => Number(!!a.assignment) - Number(!!b.assignment))
			.map((a) => ({
				value: a.id,
				label: a.name,
				keywords: [a.harness ?? '', a.owner.display_name],
				group: a.assignment ? 'Assigned elsewhere (reassign)' : 'Unassigned',
				description: a.assignment ? `on ${a.assignment.challenge_name}` : undefined
			}))
	);

	let busy = $state(false);
	async function pick(id: string) {
		const agent = byId.get(id);
		if (!agent || busy) return;
		busy = true;
		const updated = await assignAgent(agent, challenge);
		busy = false;
		if (updated) {
			open = false;
			onAssigned?.(updated);
		}
	}
</script>

<Dialog bind:open title="Assign an agent to {challenge.name}" size="md" class="[&>div]:p-0">
	{#if agents.loading && !agents.data}
		<div class="flex flex-col gap-2 p-3">
			<Skeleton class="h-8 w-full" />
			<Skeleton class="h-8 w-full" />
		</div>
	{:else}
		<ComboboxList
			{options}
			multiple={false}
			isSelected={() => false}
			onSelect={(id) => void pick(id)}
			searchPlaceholder="Pick an agent…"
			emptyText={agents.error ? 'Could not load agents' : 'No other agents in this workspace'}
		>
			{#snippet item({ option })}
				{@const agent = byId.get(option.value)}
				{#if agent}
					<Avatar name={agent.name} kind="agent" colorKey={agent.id} size="xs" />
					<span class="min-w-0 flex-1 truncate">{agent.name}</span>
					{#if option.description}
						<span class="max-w-48 truncate text-xs text-faint">{option.description}</span>
					{/if}
					{#if agent.harness}<span class="text-xs text-faint">{agent.harness}</span>{/if}
				{/if}
			{/snippet}
		</ComboboxList>
	{/if}
</Dialog>
