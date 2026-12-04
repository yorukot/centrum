<script lang="ts">
	import Button from '$lib/components/ui/Button.svelte';
	import Dialog from '$lib/components/ui/Dialog.svelte';
	import Field from '$lib/components/ui/Field.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import type { Flag } from './flags';

	/**
	 * Dismiss one or several flags without sending them, with an optional one-line message.
	 * The message becomes the flag's result and the proposing agent reads it at its next
	 * check-in ("wrong format, flags look like flag{...}").
	 */
	interface Props {
		open?: boolean;
		flags: Flag[];
		/** May be async; the dialog closes when it resolves and stays open when it throws. */
		onConfirm: (message: string) => void | Promise<void>;
	}

	let { open = $bindable(false), flags, onConfirm }: Props = $props();

	let message = $state('');
	let busy = $state(false);

	// Start empty every time the dialog opens.
	$effect(() => {
		if (open) message = '';
	});

	const single = $derived(flags.length === 1 ? flags[0] : null);
	const agents = $derived([
		...new Set(
			flags.flatMap((f) =>
				f.proposed_by.kind === 'agent' && f.proposed_by.agent ? [f.proposed_by.agent.name] : []
			)
		)
	]);
	const hint = $derived(
		agents.length === 1
			? `${agents[0]} sees this at its next check-in.`
			: agents.length > 1
				? 'The proposing agents see this at their next check-in.'
				: 'Shown with the flag in the list.'
	);

	async function confirm(event?: Event) {
		event?.preventDefault();
		if (busy) return;
		busy = true;
		try {
			await onConfirm(message.trim());
			open = false;
		} catch {
			// The caller reported it; keep the dialog open to retry.
		} finally {
			busy = false;
		}
	}
</script>

<Dialog
	bind:open
	title={single ? 'Dismiss flag?' : `Dismiss ${flags.length} flags?`}
	description="Nothing is sent to the CTF. Dismissed flags stay in the list, so they are not proposed again."
	size="sm"
	dismissible={!busy}
>
	<form class="flex flex-col gap-3" onsubmit={confirm}>
		{#if single}
			<code
				class="block max-h-24 overflow-y-auto rounded-md border border-border bg-bg-muted px-2.5 py-1.5 font-mono text-[12.5px] leading-5 break-all text-fg"
			>
				{single.value}
			</code>
		{:else}
			<p class="flex flex-wrap gap-1">
				{#each flags.slice(0, 8) as flag (flag.id)}
					<span
						class="inline-block h-5 max-w-full truncate rounded-sm bg-surface-active px-1.5 font-mono text-2xs leading-5 text-fg"
					>
						{flag.value}
					</span>
				{/each}
				{#if flags.length > 8}
					<span class="inline-flex h-5 items-center text-xs text-muted">
						and {flags.length - 8} more
					</span>
				{/if}
			</p>
		{/if}
		<Field label="Message" for="dismiss-flag-message" optional {hint}>
			<Input
				id="dismiss-flag-message"
				bind:value={message}
				maxlength={500}
				placeholder={'e.g. wrong format, flags look like flag{…}'}
				autocomplete="off"
			/>
		</Field>
	</form>
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (open = false)} disabled={busy}>Cancel</Button>
		<Button variant="primary" loading={busy} onclick={() => void confirm()}>
			{single ? 'Dismiss' : `Dismiss ${flags.length}`}
		</Button>
	{/snippet}
</Dialog>
