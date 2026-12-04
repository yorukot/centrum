<script lang="ts">
	import type { Snippet } from 'svelte';
	import { cn } from '$lib/utils';
	import type { Crumb } from './Breadcrumbs.svelte';
	import PageHeader from './PageHeader.svelte';

	interface Props {
		/** Document title (" · Centrum" is appended). Defaults to the last breadcrumb. */
		title?: string;
		breadcrumbs?: Crumb[];
		/** Custom header title area (replaces breadcrumbs). */
		heading?: Snippet;
		/** Header actions (right side). */
		actions?: Snippet;
		/** Optional 40 px bar under the header: filters, display options, view tabs. */
		toolbar?: Snippet;
		/** Right-hand properties panel (challenge detail). Scrolls independently. */
		aside?: Snippet;
		/** Width of the aside in px. Default 300. */
		asideWidth?: number;
		children: Snippet;
		/** Classes for the scrolling body. */
		class?: string;
	}

	let {
		title,
		breadcrumbs = [],
		heading,
		actions,
		toolbar,
		aside,
		asideWidth = 300,
		children,
		class: className
	}: Props = $props();

	const documentTitle = $derived(title ?? breadcrumbs.at(-1)?.label);
</script>

<svelte:head>
	<title>{documentTitle ? `${documentTitle} · Centrum` : 'Centrum'}</title>
</svelte:head>

<div class="flex h-full min-h-0 flex-col">
	<PageHeader {breadcrumbs} title={heading} {actions} />
	{#if toolbar}
		<div class="flex h-10 shrink-0 items-center gap-2 border-b border-border px-3">
			{@render toolbar()}
		</div>
	{/if}
	<div class="flex min-h-0 flex-1">
		<div class={cn('min-w-0 flex-1 overflow-y-auto', className)}>
			{@render children()}
		</div>
		{#if aside}
			<aside
				class="hidden shrink-0 overflow-y-auto border-l border-border bg-bg-subtle/40 lg:block"
				style:width="{asideWidth}px"
			>
				{@render aside()}
			</aside>
		{/if}
	</div>
</div>
