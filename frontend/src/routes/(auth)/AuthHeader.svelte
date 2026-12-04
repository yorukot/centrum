<script lang="ts">
	import Logo from '$lib/components/shell/Logo.svelte';

	let { title, subtitle }: { title: string; subtitle?: string } = $props();
</script>

<div class="mb-8 flex flex-col items-center gap-5 text-center">
	<Logo size={36} />
	<div class="flex flex-col gap-1.5">
		<h1 class="text-xl font-semibold tracking-[-0.015em] text-fg">{title}</h1>
		{#if subtitle}<p class="text-sm text-muted">{subtitle}</p>{/if}
	</div>
</div>
