<script lang="ts">
	import { CircleAlert, Construction, RefreshCw, SearchX } from '@lucide/svelte';
	import type { ApiError } from '$lib/api';
	import Button from '$lib/components/ui/Button.svelte';
	import EmptyState from '$lib/components/ui/EmptyState.svelte';

	/**
	 * Inline error state for a failed load. Problem details are shown as they came from the
	 * API; 404 and 501 (endpoint not implemented yet) get friendlier wording.
	 */
	interface Props {
		error: ApiError | null;
		/** What failed to load, e.g. "challenges". */
		what?: string;
		onRetry?: () => void;
		size?: 'sm' | 'md';
		class?: string;
	}

	let { error, what = 'this page', onRetry, size = 'md', class: className }: Props = $props();

	const notFound = $derived(error?.status === 404);
	const notImplemented = $derived(error?.status === 501);
	const title = $derived(
		notFound
			? 'Not found'
			: notImplemented
				? 'Not available yet'
				: error?.status === 0
					? 'Cannot reach Centrum'
					: `Could not load ${what}`
	);
	const description = $derived(
		notFound
			? 'It does not exist, or you do not have access to it.'
			: notImplemented
				? `The server does not implement ${what} yet (${error?.problem.instance ?? 'endpoint'}).`
				: (error?.message ?? undefined)
	);
</script>

<EmptyState
	icon={notFound ? SearchX : notImplemented ? Construction : CircleAlert}
	{title}
	{description}
	{size}
	class={className}
>
	{#if onRetry && !notFound}
		<Button size="sm" icon={RefreshCw} onclick={onRetry}>Retry</Button>
	{/if}
</EmptyState>
