<script lang="ts" module>
	import type { DefaultPromptRef } from '$lib/features/prompts/prompts';
	import type { Agent } from './agents';

	/** One agent's outcome: its full AGENTS.md (with the token), or why there is none. */
	export interface AgentsMdResult {
		name: string;
		agent: Pick<Agent, 'id' | 'assignment'> | null;
		/** The AGENTS.md with credentials; null when the step failed. */
		agentsMd: string | null;
		error: string | null;
		/** Muted remark next to a successful row, e.g. "existing token". */
		note?: string;
		/** Left out on purpose (not yours, archived): `error` says why; not a failure. */
		skipped?: boolean;
		/** The default prompt the file ends with. */
		defaultPrompt?: DefaultPromptRef | null;
	}
</script>

<script lang="ts">
	import { tick, type Snippet } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import {
		Check,
		CircleAlert,
		CircleSlash,
		ClipboardCopy,
		FileArchive,
		Flag,
		TriangleAlert
	} from '@lucide/svelte';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import { toast } from '$lib/components/ui/toast';
	import { cn, copyText } from '$lib/utils';
	import AgentsMdPreview from './AgentsMdPreview.svelte';
	import { downloadAgentsZip } from './bulk';
	import DefaultPromptNote from './DefaultPromptNote.svelte';

	/**
	 * Several agents' AGENTS.md files: a copy button per agent and "Download all (.zip)".
	 * Used by the create dialog and by "Generate AGENTS.md" on the Agents list.
	 */
	interface Props {
		results: AgentsMdResult[];
		/** Name of the downloaded zip. */
		zipName: string;
		/** Extra items for the status line ("stopped after …"). */
		status?: Snippet;
	}

	let { results, zipName, status }: Props = $props();

	const succeeded = $derived(results.filter((r) => r.agentsMd !== null));
	const failed = $derived(results.filter((r) => r.agentsMd === null && !r.skipped));
	const skipped = $derived(results.filter((r) => r.skipped).length);
	// One workspace default: show it once, from the newest file that has one.
	const defaultPrompt = $derived(results.findLast((r) => r.defaultPrompt)?.defaultPrompt ?? null);
	const copied = new SvelteSet<string>();
	let manualFor = $state<string | null>(null);
	let manualPreview = $state<AgentsMdPreview | null>(null);
	const manualResult = $derived(results.find((r) => r.name === manualFor && r.agentsMd));

	async function copyFor(result: AgentsMdResult) {
		if (result.agentsMd === null) return;
		if (await copyText(result.agentsMd)) {
			copied.add(result.name);
			if (manualFor === result.name) manualFor = null;
			toast.success(`AGENTS.md for ${result.name} copied`);
			return;
		}
		manualFor = result.name;
		// The preview mounts for this agent; then its text is selected for ⌘C.
		await tick();
		await manualPreview?.selectAll();
	}
</script>

{#snippet assignment(name: string | null | undefined, className = '')}
	{#if name}
		<span class={cn('flex min-w-0 items-center gap-1 text-xs text-muted', className)}>
			<Flag class="size-3 shrink-0 text-faint" />
			<span class="truncate">{name}</span>
		</span>
	{:else}
		<span class={cn('text-xs text-faint', className)}>Not assigned</span>
	{/if}
{/snippet}

<div class="flex flex-col gap-3">
	{#if succeeded.length}
		<div
			class="flex items-center gap-2 rounded-md border border-warning/30 bg-warning/8 px-3 py-2 text-xs text-fg"
		>
			<TriangleAlert class="size-4 shrink-0 text-warning" />
			<p class="min-w-0 flex-1">
				Each AGENTS.md contains its agent's token: keep it private. Paste it into the agent (Codex,
				Claude Code or OpenCode), followed by your prompt.
			</p>
		</div>
		<div class="flex items-center gap-2">
			<span class="flex items-center gap-1.5 text-xs text-muted">
				<span class="tabular">{copied.size} of {succeeded.length} copied</span>
				{#if failed.length}
					<span aria-hidden="true">·</span>
					<span class="text-danger">{failed.length} failed</span>
				{/if}
				{#if skipped}
					<span aria-hidden="true">·</span>
					<span>{skipped} skipped</span>
				{/if}
				{@render status?.()}
			</span>
			<span class="flex-1"></span>
			<Button
				size="sm"
				icon={FileArchive}
				onclick={() =>
					downloadAgentsZip(
						zipName,
						succeeded.map((r) => ({ name: r.name, content: r.agentsMd ?? '' }))
					)}
			>
				Download all (.zip)
			</Button>
		</div>
	{/if}

	<DefaultPromptNote prompt={defaultPrompt} />

	<ul class="flex flex-col divide-y divide-border rounded-md border border-border">
		{#each results as result (result.name)}
			<li class="flex h-10 min-w-0 items-center gap-2.5 pr-1.5 pl-3">
				{#if result.agentsMd !== null && result.agent}
					{@const done = copied.has(result.name)}
					<Avatar name={result.name} kind="agent" colorKey={result.agent.id} size="xs" />
					<a
						href="/agents/{result.agent.id}"
						class="w-36 shrink-0 truncate font-mono text-xs font-medium text-fg hover:underline"
						title={result.name}
					>
						{result.name}
					</a>
					{@render assignment(result.agent.assignment?.challenge_name, 'min-w-0 flex-1')}
					{#if result.note}
						<span class="shrink-0 text-xs text-faint">{result.note}</span>
					{/if}
					<Button
						variant={done ? 'ghost' : 'secondary'}
						size="sm"
						icon={done ? Check : ClipboardCopy}
						class={cn('w-40', done && 'text-success')}
						aria-label="Copy AGENTS.md for {result.name}"
						onclick={() => copyFor(result)}
					>
						{done ? 'Copied' : 'Copy AGENTS.md'}
					</Button>
				{:else}
					{#if result.skipped}
						<CircleSlash class="size-4 shrink-0 text-faint" />
					{:else}
						<CircleAlert class="size-4 shrink-0 text-danger" />
					{/if}
					{#if result.agent}
						<a
							href="/agents/{result.agent.id}"
							class="w-36 shrink-0 truncate font-mono text-xs font-medium text-fg hover:underline"
							title={result.name}
						>
							{result.name}
						</a>
					{:else}
						<span
							class="w-36 shrink-0 truncate font-mono text-xs font-medium text-muted"
							title={result.name}
						>
							{result.name}
						</span>
					{/if}
					<span
						class={cn(
							'min-w-0 flex-1 truncate text-xs',
							result.skipped ? 'text-muted' : 'text-danger'
						)}
						title={result.error}
					>
						{result.error}
					</span>
				{/if}
			</li>
		{/each}
	</ul>
	{#if manualResult?.agentsMd}
		{#key manualResult.name}
			<AgentsMdPreview
				bind:this={manualPreview}
				content={manualResult.agentsMd}
				label="{manualResult.name}.md"
				manual
				expanded
			/>
		{/key}
	{/if}
</div>
