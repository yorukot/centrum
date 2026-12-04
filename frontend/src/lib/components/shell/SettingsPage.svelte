<script lang="ts">
	import type { Snippet } from 'svelte';
	import Page from './Page.svelte';

	interface Props {
		title: string;
		description?: string;
		actions?: Snippet;
		children: Snippet;
	}

	let { title, description, actions, children }: Props = $props();
</script>

<Page breadcrumbs={[{ label: 'Settings', href: '/settings/general' }, { label: title }]} {actions}>
	<div class="mx-auto flex w-full max-w-2xl flex-col gap-8 px-8 pt-10 pb-16">
		<div class="flex flex-col gap-1">
			<h1 class="text-2xl font-semibold tracking-[-0.018em] text-fg">{title}</h1>
			{#if description}<p class="text-sm text-muted">{description}</p>{/if}
		</div>
		{@render children()}
	</div>
</Page>
