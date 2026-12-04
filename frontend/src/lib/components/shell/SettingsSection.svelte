<script lang="ts">
	import type { Snippet } from 'svelte';

	interface Props {
		title: string;
		description?: string;
		/** Rows (SettingsRow) or any content; rendered in a bordered group. */
		children: Snippet;
	}

	let { title, description, children }: Props = $props();
</script>

<section class="flex flex-col gap-3">
	<div class="flex flex-col gap-0.5">
		<h2 class="text-base font-medium text-fg">{title}</h2>
		{#if description}<p class="text-sm text-muted">{description}</p>{/if}
	</div>
	<div class="flex flex-col rounded-lg border border-border bg-bg">
		{@render children()}
	</div>
</section>
