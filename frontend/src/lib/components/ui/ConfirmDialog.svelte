<script lang="ts">
	import type { Snippet } from 'svelte';
	import Button from './Button.svelte';
	import Dialog from './Dialog.svelte';

	interface Props {
		open?: boolean;
		title: string;
		description?: string;
		confirmLabel?: string;
		cancelLabel?: string;
		/** `danger` for destructive actions (revoke, delete, archive). */
		variant?: 'primary' | 'danger';
		/** May be async; the button shows a spinner and the dialog closes when it resolves. */
		onConfirm: () => void | Promise<void>;
		onCancel?: () => void;
		children?: Snippet;
	}

	let {
		open = $bindable(false),
		title,
		description,
		confirmLabel = 'Confirm',
		cancelLabel = 'Cancel',
		variant = 'primary',
		onConfirm,
		onCancel,
		children
	}: Props = $props();

	let busy = $state(false);

	async function confirm() {
		busy = true;
		try {
			await onConfirm();
			open = false;
		} finally {
			busy = false;
		}
	}
</script>

<Dialog bind:open {title} {description} {children} size="sm" dismissible={!busy}>
	{#snippet footer()}
		<Button
			variant="ghost"
			onclick={() => {
				open = false;
				onCancel?.();
			}}
			disabled={busy}
		>
			{cancelLabel}
		</Button>
		<Button
			{variant}
			loading={busy}
			onclick={confirm}
			data-autofocus={variant === 'danger' ? undefined : ''}
		>
			{confirmLabel}
		</Button>
	{/snippet}
</Dialog>
