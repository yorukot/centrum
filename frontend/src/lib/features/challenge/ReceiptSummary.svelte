<script lang="ts">
	import { CheckCheck, Eye } from '@lucide/svelte';
	import { api, unwrap, type Schema } from '$lib/api';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import * as Popover from '$lib/components/ui/popover';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import Spinner from '$lib/components/ui/Spinner.svelte';

	/**
	 * "Retrieved by 1 of 2 · 1 acknowledged" under a message, with a popover listing each
	 * agent's receipt (GET …/messages/{id}/receipts, loaded on open). Retrieval means the agent
	 * pulled it from its inbox; acknowledgement means it reported processing it — neither
	 * means it agreed or acted.
	 */
	let { message, challengeId }: { message: Schema<'Message'>; challengeId: string } = $props();

	let open = $state(false);
	let receipts = $state<Schema<'Receipt'>[] | null>(null);
	let loading = $state(false);

	const counts = $derived(message.receipt_counts);
	const targeted = $derived(message.recipients.type === 'agents');
	const total = $derived(message.recipients.agents.length);

	$effect(() => {
		if (!open) return;
		loading = true;
		void unwrap(
			api.GET('/challenges/{challengeId}/messages/{messageId}/receipts', {
				params: { path: { challengeId, messageId: message.id } }
			})
		)
			.then((r) => (receipts = r.items))
			.catch(() => (receipts = []))
			.finally(() => (loading = false));
	});
</script>

<Popover.Root bind:open>
	<Popover.Trigger>
		{#snippet child({ props })}
			<button
				{...props}
				type="button"
				class="flex items-center gap-1 self-start rounded-sm text-2xs text-faint hover:text-muted"
			>
				<Eye class="size-3" />
				{#if targeted}
					Retrieved by {counts.retrieved} of {total}
				{:else}
					Retrieved by {counts.retrieved} agent{counts.retrieved === 1 ? '' : 's'}
				{/if}
				{#if counts.acknowledged}
					<span>·</span><CheckCheck class="size-3" />{counts.acknowledged} acknowledged
				{/if}
			</button>
		{/snippet}
	</Popover.Trigger>
	<Popover.Content class="w-80 p-0">
		<div class="border-b border-border px-3 py-2 text-xs font-medium text-muted">Delivery</div>
		<div class="flex flex-col py-1">
			{#if loading && !receipts}
				<div class="flex justify-center py-4"><Spinner /></div>
			{:else if receipts && receipts.length === 0}
				<p class="px-3 py-3 text-xs text-muted">No agent has retrieved this message yet.</p>
			{:else if receipts}
				{#each receipts as receipt (receipt.agent.id)}
					<div class="flex items-center gap-2 px-3 py-1.5 text-xs">
						<Avatar name={receipt.agent.name} kind="agent" colorKey={receipt.agent.id} size="xs" />
						<span class="min-w-0 flex-1 truncate text-fg">{receipt.agent.name}</span>
						<span class="text-faint">
							{#if receipt.acknowledged_at}
								acknowledged <RelativeTime date={receipt.acknowledged_at} class="text-xs" />
							{:else if receipt.retrieved_at}
								retrieved <RelativeTime date={receipt.retrieved_at} class="text-xs" />
							{:else}
								not retrieved
							{/if}
						</span>
					</div>
				{/each}
			{/if}
		</div>
		<p class="border-t border-border px-3 py-2 text-2xs text-faint">
			Acknowledged means the agent reported processing the message, not that it agreed or acted on
			it.
		</p>
	</Popover.Content>
</Popover.Root>
