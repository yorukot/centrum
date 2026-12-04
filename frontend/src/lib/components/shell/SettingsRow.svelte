<script lang="ts">
	import type { Snippet } from 'svelte';

	interface Props {
		label: string;
		description?: string;
		/** id of the control, so the label is clickable. */
		for?: string;
		/** The control (Switch, Select, Button…), right-aligned. */
		children: Snippet;
	}

	let { label, description, for: htmlFor, children }: Props = $props();
</script>

<div class="flex min-h-14 items-center gap-6 border-b border-border px-4 py-3 last:border-0">
	<div class="flex min-w-0 flex-1 flex-col gap-0.5">
		<label for={htmlFor} class="text-sm font-medium text-fg">{label}</label>
		{#if description}<p class="text-xs text-muted">{description}</p>{/if}
	</div>
	<div class="flex shrink-0 items-center gap-2">{@render children()}</div>
</div>
