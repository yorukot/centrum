<script lang="ts">
	import type { Snippet } from 'svelte';

	interface Props {
		id: string;
		title: string;
		description?: string;
		children: Snippet;
	}

	let { id, title, description, children }: Props = $props();
</script>

<section
	{id}
	class="flex scroll-mt-16 flex-col gap-5 border-b border-border py-12 first:pt-8 last:border-0"
>
	<header class="flex flex-col gap-1">
		<h2 class="text-xl font-semibold tracking-[-0.012em] text-fg">{title}</h2>
		{#if description}<p class="max-w-2xl text-sm text-muted">{description}</p>{/if}
	</header>
	{@render children()}
</section>
