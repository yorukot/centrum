<script lang="ts">
	import { ApiError, api, unwrap } from '$lib/api';
	import Button from '$lib/components/ui/Button.svelte';
	import Dialog from '$lib/components/ui/Dialog.svelte';
	import Field from '$lib/components/ui/Field.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import Textarea from '$lib/components/ui/Textarea.svelte';
	import { toast } from '$lib/components/ui/toast';
	import type { Agent } from './agents';
	import HarnessChips from './HarnessChips.svelte';

	/**
	 * Edit an agent identity: PATCH /agents/{agentId}. 409 name-taken and 422 errors show
	 * inline. Creating agents (one or many) is `CreateAgentsDialog`.
	 */
	interface Props {
		open?: boolean;
		agent: Agent | null;
		onSaved?: (agent: Agent) => void;
	}

	let { open = $bindable(false), agent = null, onSaved }: Props = $props();

	let name = $state('');
	let harness = $state('');
	let model = $state('');
	let description = $state('');
	let busy = $state(false);
	let error = $state<string | null>(null);
	let fieldErrors = $state<Record<string, string>>({});

	$effect(() => {
		if (!open) return;
		name = agent?.name ?? '';
		harness = agent?.harness ?? '';
		model = agent?.model ?? '';
		description = agent?.description ?? '';
		error = null;
		fieldErrors = {};
	});

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		if (!agent || !name.trim()) return;
		busy = true;
		error = null;
		fieldErrors = {};
		const fields = {
			name: name.trim(),
			harness: harness.trim() || null,
			model: model.trim() || null,
			description: description.trim()
		};
		try {
			const saved = await unwrap(
				api.PATCH('/agents/{agentId}', {
					params: { path: { agentId: agent.id } },
					body: fields
				})
			);
			open = false;
			toast.success('Agent updated');
			onSaved?.(saved);
		} catch (e) {
			if (!(e instanceof ApiError)) error = 'Something went wrong';
			else if (e.is('validation')) fieldErrors = e.fieldErrors;
			else if (e.is('name-taken')) fieldErrors = { name: 'Another agent already uses this name.' };
			else error = e.message;
		} finally {
			busy = false;
		}
	}
</script>

<Dialog bind:open title="Edit {agent?.name ?? 'agent'}">
	<form id="agent-form" class="flex flex-col gap-4" onsubmit={submit} novalidate>
		<Field
			label="Name"
			for="agent-name"
			error={fieldErrors.name}
			hint="Unique in the workspace, e.g. claude-pwn-1."
		>
			<Input
				id="agent-name"
				bind:value={name}
				placeholder="claude-pwn-1"
				maxlength={100}
				autocomplete="off"
				inputClass="font-mono"
				invalid={!!fieldErrors.name}
			/>
		</Field>
		<div class="grid grid-cols-2 gap-3">
			<Field label="Harness" for="agent-harness" optional error={fieldErrors.harness}>
				<Input
					id="agent-harness"
					bind:value={harness}
					placeholder="claude-code"
					maxlength={100}
					autocomplete="off"
					invalid={!!fieldErrors.harness}
				/>
			</Field>
			<Field label="Model" for="agent-model" optional error={fieldErrors.model}>
				<Input
					id="agent-model"
					bind:value={model}
					placeholder="claude-opus-4"
					maxlength={100}
					autocomplete="off"
					invalid={!!fieldErrors.model}
				/>
			</Field>
		</div>
		<HarnessChips bind:value={harness} class="-mt-2" />
		<Field label="Description" for="agent-description" optional error={fieldErrors.description}>
			<Textarea
				id="agent-description"
				bind:value={description}
				placeholder="Where it runs and what it is good at"
				minRows={2}
				maxRows={6}
				maxlength={2000}
				invalid={!!fieldErrors.description}
			/>
		</Field>
		{#if error}<p role="alert" class="text-xs text-danger">{error}</p>{/if}
	</form>
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (open = false)}>Cancel</Button>
		<Button
			type="submit"
			form="agent-form"
			variant="primary"
			loading={busy}
			disabled={!name.trim()}
		>
			Save changes
		</Button>
	{/snippet}
</Dialog>
