<script lang="ts">
	import Button from '$lib/components/ui/Button.svelte';
	import Dialog from '$lib/components/ui/Dialog.svelte';
	import AgentsMdHandoff from './AgentsMdHandoff.svelte';
	import type { AgentTokenCreated } from './agents';

	/**
	 * A freshly created (or rotated) token: copy the agent's AGENTS.md, which carries it, and
	 * paste it into the harness. The only time the token is visible; not dismissible by
	 * clicking outside.
	 */
	interface Props {
		open?: boolean;
		agentName: string;
		created: AgentTokenCreated | null;
		/** The token replaced an older one (rotation). */
		rotated?: boolean;
		onClose?: () => void;
	}

	let { open = $bindable(false), agentName, created, rotated = false, onClose }: Props = $props();

	function done() {
		open = false;
		onClose?.();
	}
</script>

<Dialog
	bind:open
	onOpenChange={(next) => {
		if (!next) onClose?.();
	}}
	title={rotated ? `Token rotated for ${agentName}` : `Token created for ${agentName}`}
	description={rotated
		? 'The old token no longer works. Give the agent its new AGENTS.md.'
		: 'Give the agent its AGENTS.md: it explains the workflow and sets up the token.'}
	size="md"
	dismissible={false}
>
	{#if created}
		<AgentsMdHandoff {agentName} {created} />
	{/if}
	{#snippet footer()}
		<Button variant="primary" onclick={done}>Done</Button>
	{/snippet}
</Dialog>
