<script lang="ts">
	import { ApiError, api, unwrap } from '$lib/api';
	import Button from '$lib/components/ui/Button.svelte';
	import Dialog from '$lib/components/ui/Dialog.svelte';
	import Field from '$lib/components/ui/Field.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import Select from '$lib/components/ui/Select.svelte';
	import type { Agent, AgentTokenCreated } from './agents';

	/** POST /agents/{agentId}/tokens — the result carries the secret, shown once by the caller. */
	interface Props {
		open?: boolean;
		agent: Pick<Agent, 'id' | 'name'> | null;
		onCreated?: (created: AgentTokenCreated) => void;
	}

	let { open = $bindable(false), agent, onCreated }: Props = $props();

	const expiryOptions = [
		{ value: 'never', label: 'Never' },
		{ value: '7', label: '7 days' },
		{ value: '30', label: '30 days' },
		{ value: '90', label: '90 days' },
		{ value: '365', label: '1 year' }
	];

	let name = $state('');
	let expiry = $state('never');
	let busy = $state(false);
	let error = $state<string | null>(null);
	let fieldErrors = $state<Record<string, string>>({});

	$effect(() => {
		if (!open) return;
		name = '';
		expiry = 'never';
		error = null;
		fieldErrors = {};
	});

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		if (!agent) return;
		busy = true;
		error = null;
		fieldErrors = {};
		try {
			const created = await unwrap(
				api.POST('/agents/{agentId}/tokens', {
					params: { path: { agentId: agent.id } },
					body: {
						...(name.trim() ? { name: name.trim() } : {}),
						expires_in_days: expiry === 'never' ? null : Number(expiry)
					}
				})
			);
			open = false;
			onCreated?.(created);
		} catch (e) {
			if (e instanceof ApiError && e.is('validation')) fieldErrors = e.fieldErrors;
			else error = e instanceof Error ? e.message : 'Could not create the token';
		} finally {
			busy = false;
		}
	}
</script>

<Dialog
	bind:open
	title="Create token"
	description={agent
		? `A new API token for ${agent.name}. Use one token per machine or harness so each can be revoked on its own.`
		: undefined}
	size="sm"
>
	<form id="create-token" class="flex flex-col gap-4" onsubmit={submit} novalidate>
		<Field label="Name" for="token-name" optional error={fieldErrors.name}>
			<Input
				id="token-name"
				bind:value={name}
				placeholder="laptop, ci-runner, lab-vm…"
				maxlength={100}
				autocomplete="off"
				invalid={!!fieldErrors.name}
			/>
		</Field>
		<Field label="Expires" for="token-expiry" error={fieldErrors.expires_in_days}>
			<Select id="token-expiry" options={expiryOptions} bind:value={expiry} />
		</Field>
		{#if error}<p role="alert" class="text-xs text-danger">{error}</p>{/if}
	</form>
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (open = false)}>Cancel</Button>
		<Button type="submit" form="create-token" variant="primary" loading={busy}>Create token</Button>
	{/snippet}
</Dialog>
