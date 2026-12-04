<script lang="ts">
	import { ApiError, api, unwrap } from '$lib/api';
	import Button from '$lib/components/ui/Button.svelte';
	import Dialog from '$lib/components/ui/Dialog.svelte';
	import Spinner from '$lib/components/ui/Spinner.svelte';
	import AgentsMdResults, { type AgentsMdResult } from './AgentsMdResults.svelte';
	import { isOwnAgent, type Agent } from './agents';
	import { generateAgentsMd } from './bulk';

	/**
	 * "Generate AGENTS.md" for the selected agents: an agent whose AGENTS.md already carries
	 * its token keeps it; the others get a new token (old tokens stay active, so running
	 * agents keep working). Then a copy button per agent and "Download all (.zip)".
	 */
	interface Props {
		open?: boolean;
		agents: Agent[];
		/** After the run (tokens were created): refresh the list. */
		onDone?: () => void;
	}

	let { open = $bindable(false), agents, onDone }: Props = $props();

	let running = $state(false);
	let progress = $state(0);
	let total = $state(0);
	let results = $state.raw<AgentsMdResult[]>([]);
	let stopRequested = false;

	const generated = $derived(results.filter((r) => r.note === 'new token').length);
	const skippedCount = $derived(results.filter((r) => r.skipped).length);
	const summary = $derived.by(() => {
		if (skippedCount === results.length)
			return "Nothing to generate: only an agent's owner can get its AGENTS.md.";
		const head = generated
			? `${generated} ${generated === 1 ? 'agent' : 'agents'} got a new token; older tokens stay active.`
			: 'Your selected agents already had an AGENTS.md with their token.';
		return skippedCount
			? `${head} ${skippedCount} skipped (other people's or archived agents).`
			: head;
	});

	function message(e: unknown): string {
		return e instanceof ApiError || e instanceof Error ? e.message : 'Failed';
	}

	async function run(targets: Agent[]) {
		running = true;
		stopRequested = false;
		progress = 0;
		total = targets.length;
		results = [];
		const out: AgentsMdResult[] = [];
		for (const agent of targets) {
			if (stopRequested) break;
			const base = { name: agent.name, agent };
			// Only the owner may get an agent's AGENTS.md (the server answers 403 to others).
			if (!isOwnAgent(agent)) {
				const owner = agent.owner.display_name;
				out.push({
					...base,
					agentsMd: null,
					skipped: true,
					error: `Skipped: only ${owner} can get this agent's AGENTS.md`
				});
			} else if (agent.archived_at) {
				out.push({ ...base, agentsMd: null, skipped: true, error: 'Skipped: archived' });
			} else {
				try {
					const md = await unwrap(
						api.GET('/agents/{agentId}/agents-md', { params: { path: { agentId: agent.id } } })
					);
					if (md.includes_credentials === true) {
						out.push({
							...base,
							agentsMd: md.content,
							error: null,
							note: 'existing token',
							defaultPrompt: md.default_prompt
						});
					} else {
						const created = await generateAgentsMd(agent.id);
						out.push({
							...base,
							agentsMd: created.agents_md,
							error: null,
							note: 'new token',
							defaultPrompt: created.default_prompt
						});
					}
				} catch (e) {
					out.push({ ...base, agentsMd: null, error: message(e) });
				}
			}
			progress = out.length;
			results = [...out];
		}
		running = false;
		if (out.some((r) => r.note === 'new token')) onDone?.();
	}

	// Run once each time the dialog opens, for the agents selected then.
	let started = false;
	$effect(() => {
		if (!open) {
			started = false;
			return;
		}
		if (started) return;
		started = true;
		void run([...agents]);
	});

	function openChange(next: boolean) {
		if (next) return;
		stopRequested = true;
		// Drop the copies: they carry tokens.
		results = [];
	}
</script>

<Dialog
	bind:open
	onOpenChange={openChange}
	title={running
		? `Generating AGENTS.md for ${total} ${total === 1 ? 'agent' : 'agents'}`
		: 'AGENTS.md ready'}
	description={running ? undefined : summary}
	size="lg"
	dismissible={!running}
>
	{#if running && results.length === 0}
		<div class="flex items-center gap-2 py-6 text-xs text-muted">
			<Spinner size={12} />
			Checking {total}
			{total === 1 ? 'agent' : 'agents'}…
		</div>
	{:else}
		<AgentsMdResults {results} zipName="centrum-agents-md.zip">
			{#snippet status()}
				{#if running}
					<span aria-hidden="true">·</span>
					<span class="flex items-center gap-1.5">
						<Spinner size={12} />{progress} / {total}
					</span>
				{/if}
			{/snippet}
		</AgentsMdResults>
	{/if}
	{#snippet footer()}
		{#if running}
			<Button variant="ghost" onclick={() => (stopRequested = true)}>Stop</Button>
		{:else}
			<Button
				variant="primary"
				onclick={() => {
					open = false;
					results = [];
				}}
			>
				Done
			</Button>
		{/if}
	{/snippet}
</Dialog>
