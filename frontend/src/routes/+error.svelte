<script lang="ts">
	import { page } from '$app/state';
	import { CircleAlert, RefreshCw } from '@lucide/svelte';
	import Logo from '$lib/components/shell/Logo.svelte';
	import Button from '$lib/components/ui/Button.svelte';
</script>

<svelte:head><title>{page.status} · Centrum</title></svelte:head>

<div class="flex min-h-dvh flex-col items-center justify-center gap-6 bg-bg px-6 text-center">
	<Logo size={32} />
	<div class="flex max-w-sm flex-col items-center gap-2">
		<div class="flex items-center gap-2 text-base font-medium text-fg">
			<CircleAlert class="size-4 text-danger" />
			{page.status === 404 ? 'Page not found' : 'Something went wrong'}
		</div>
		<p class="text-sm text-muted">
			{page.status === 404
				? 'This page does not exist, or you do not have access to it.'
				: (page.error?.message ?? 'The Centrum server could not be reached.')}
		</p>
	</div>
	<div class="flex gap-2">
		<Button icon={RefreshCw} onclick={() => location.reload()}>Retry</Button>
		<Button variant="primary" href="/">Go home</Button>
	</div>
</div>
