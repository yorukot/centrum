<script lang="ts">
	import { onMount } from 'svelte';
	import { Check, ClipboardCopy, Download } from '@lucide/svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import CopyButton from '$lib/components/ui/CopyButton.svelte';
	import { toast } from '$lib/components/ui/toast';
	import { copyText } from '$lib/utils';
	import AgentsMdPreview from './AgentsMdPreview.svelte';
	import DefaultPromptNote from './DefaultPromptNote.svelte';
	import { downloadText, type AgentTokenCreated } from './agents';

	/**
	 * Hand a new token to its agent: copy AGENTS.md (it carries the token) and paste it into
	 * the harness. When the clipboard is unavailable, the preview opens with the text selected.
	 */
	interface Props {
		agentName: string;
		created: AgentTokenCreated;
		/** Under the copy button: where to paste it. */
		hint?: string;
		/** On the preview: why to keep it private. */
		warning?: string;
	}

	let {
		agentName,
		created,
		hint = 'Paste this into your agent (Codex, Claude Code or OpenCode), followed by your prompt.',
		warning = "Contains this agent's token. Keep it private; you can copy it again from the agent's page."
	}: Props = $props();

	let copied = $state(false);
	let manual = $state(false);
	let expanded = $state(false);
	let preview = $state<AgentsMdPreview | null>(null);
	let copyButton = $state<HTMLElement | null>(null);

	// Shown in place of a form (create dialog): start on the copy button.
	onMount(() => copyButton?.focus({ preventScroll: true }));

	async function copyAgentsMd() {
		if (await copyText(created.agents_md)) {
			copied = true;
			manual = false;
			toast.success(`AGENTS.md for ${agentName} copied`);
			return;
		}
		copied = false;
		manual = true;
		await preview?.selectAll();
	}
</script>

<div class="flex flex-col gap-3">
	<div class="flex flex-col gap-1.5">
		<Button
			variant="primary"
			class="h-10 w-full text-sm"
			icon={copied ? Check : ClipboardCopy}
			bind:ref={copyButton}
			data-autofocus
			onclick={copyAgentsMd}
		>
			{copied ? 'Copied AGENTS.md' : 'Copy AGENTS.md'}
		</Button>
		<p class="text-center text-xs text-muted">{hint}</p>
	</div>

	<DefaultPromptNote prompt={created.default_prompt} />

	<AgentsMdPreview
		bind:this={preview}
		bind:expanded
		content={created.agents_md}
		{manual}
		{warning}
	/>

	<div class="-mt-1 flex items-center gap-1">
		<Button
			variant="ghost"
			size="sm"
			icon={Download}
			onclick={() => downloadText('AGENTS.md', created.agents_md)}
		>
			Download AGENTS.md
		</Button>
		<CopyButton
			value={created.env_file}
			label="Copy centrum.env"
			toastMessage="centrum.env copied"
			size="sm"
		>
			Copy centrum.env
		</CopyButton>
	</div>
</div>
